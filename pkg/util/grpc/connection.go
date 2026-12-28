//
// DISCLAIMER
//
// Copyright 2026 ArangoDB GmbH, Cologne, Germany
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.
//
// Copyright holder is ArangoDB GmbH, Cologne, Germany
//

package grpc

import (
	"context"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/connectivity"
	pbHealth "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"

	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

const (
	// ConnectionFailureMinAge is the age a connection needs before a failed call can replace it. A target which is
	// down fails every call, so without it each call would dial again.
	ConnectionFailureMinAge = 5 * time.Second

	// ConnectionFailureDrain is the time the calls in flight get to finish on a connection which got replaced
	// after a failure
	ConnectionFailureDrain = 30 * time.Second

	// ConnectionExpiryDrain is the time the calls in flight get to finish on a connection which got replaced
	// because of its age
	ConnectionExpiryDrain = 10 * time.Minute

	connectionHealthTimeout = 2 * time.Second
)

// ConnectionDialer creates the connection and returns how long it is used
type ConnectionDialer func(ctx context.Context) (*grpc.ClientConn, time.Duration, error)

// Connection is a cached client connection which is replaced when its target stops answering.
//
// A gRPC connection stays on the address it is connected to for as long as the transport works. Behind a Kubernetes
// Service this is one Pod, also after this Pod turned not ready: only a new connection goes through the Service
// again and reaches a ready Pod.
type Connection interface {
	cache.Object[*grpc.ClientConn]

	// Reset replaces the connection, if conn is still the current one: the next Get dials again
	Reset(conn *grpc.ClientConn)

	// Failed reports the error of a call on the connection. The connection is replaced if the error says that the
	// target did not answer, unless it has just been created. Returns true if the connection got replaced.
	Failed(conn *grpc.ClientConn, err error) bool

	// Check asks the target of the connection for its health, and always replaces the connection if the target
	// does not report itself as serving
	Check(ctx context.Context, conn *grpc.ClientConn) error
}

// ConnectionOptions tune when a Connection is replaced and closed
type ConnectionOptions struct {
	// FailureMinAge is the age a connection needs before a failed call can replace it
	FailureMinAge time.Duration

	// FailureDrain is the time the calls in flight get to finish on a connection replaced after a failure
	FailureDrain time.Duration

	// ExpiryDrain is the time the calls in flight get to finish on a connection replaced because of its age
	ExpiryDrain time.Duration
}

// NewConnection returns the Connection which dials with the dialer
func NewConnection(dialer ConnectionDialer, mods ...util.Mod[ConnectionOptions]) Connection {
	opts := ConnectionOptions{
		FailureMinAge: ConnectionFailureMinAge,
		FailureDrain:  ConnectionFailureDrain,
		ExpiryDrain:   ConnectionExpiryDrain,
	}

	util.ApplyMods(&opts, mods...)

	return &connection{dialer: dialer, opts: opts}
}

type connection struct {
	lock sync.Mutex

	dialer ConnectionDialer
	opts   ConnectionOptions

	conn    *grpc.ClientConn
	created time.Time
	eol     time.Time
}

func (c *connection) Init(ctx context.Context) error {
	_, err := c.Get(ctx)
	return err
}

func (c *connection) Get(ctx context.Context) (*grpc.ClientConn, error) {
	conn, _, err := c.GetWithTTL(ctx)
	return conn, err
}

func (c *connection) GetWithTTL(ctx context.Context) (*grpc.ClientConn, time.Duration, error) {
	c.lock.Lock()
	defer c.lock.Unlock()

	if c.conn != nil && time.Now().Before(c.eol) {
		return c.conn, time.Until(c.eol), nil
	}

	conn, ttl, err := c.dialer(ctx)
	if err != nil {
		return nil, 0, err
	}

	if c.conn != nil {
		retire(c.conn, c.opts.ExpiryDrain)
		c.conn = nil
	}

	if ttl <= 0 {
		// Not cached, the caller owns the connection
		return conn, 0, nil
	}

	c.conn = conn
	c.created = time.Now()
	c.eol = c.created.Add(ttl)

	return c.conn, ttl, nil
}

func (c *connection) Reset(conn *grpc.ClientConn) {
	c.lock.Lock()
	defer c.lock.Unlock()

	c.reset(conn)
}

func (c *connection) reset(conn *grpc.ClientConn) bool {
	if conn == nil || c.conn != conn {
		// Already replaced
		return false
	}

	retire(c.conn, c.opts.FailureDrain)
	c.conn = nil

	return true
}

func (c *connection) Failed(conn *grpc.ClientConn, err error) bool {
	if !IsConnectionFailure(err) {
		return false
	}

	c.lock.Lock()
	defer c.lock.Unlock()

	if time.Since(c.created) < c.opts.FailureMinAge {
		return false
	}

	return c.reset(conn)
}

func (c *connection) Check(ctx context.Context, conn *grpc.ClientConn) error {
	err := HealthCheck(ctx, conn)
	if err != nil {
		c.Reset(conn)
	}

	return err
}

// retire closes the connection which is not handed out anymore. A connected one is closed after the drain, so the
// calls in flight can finish.
func retire(conn *grpc.ClientConn, drain time.Duration) {
	if conn.GetState() != connectivity.Ready {
		// Nothing is in flight without a transport
		_ = conn.Close()
		return
	}

	time.AfterFunc(drain, func() {
		_ = conn.Close()
	})
}

// IsConnectionFailure returns true if the error says that the target of the call did not answer
func IsConnectionFailure(err error) bool {
	switch status.Code(err) {
	case codes.Unavailable, codes.Internal, codes.DeadlineExceeded:
		return true
	default:
		return false
	}
}

// HealthCheck returns an error unless the target of the connection reports itself as serving
func HealthCheck(ctx context.Context, conn *grpc.ClientConn) error {
	ctx, cancel := context.WithTimeout(ctx, connectionHealthTimeout)
	defer cancel()

	resp, err := pbHealth.NewHealthClient(conn).Check(ctx, &pbHealth.HealthCheckRequest{})
	if err != nil {
		return err
	}

	if s := resp.GetStatus(); s != pbHealth.HealthCheckResponse_SERVING {
		return errors.Errorf("Service is not serving: %s", s.String())
	}

	return nil
}
