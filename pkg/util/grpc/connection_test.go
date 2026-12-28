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
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/connectivity"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	pbHealth "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"

	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

// connectionTestServer is a gRPC server which only serves the health service
type connectionTestServer struct {
	address string
	health  *health.Server
	server  *grpc.Server
}

// testCredentials returns the TLS credentials of a test server, and the ones of a client which verifies its certificate
func testCredentials(t *testing.T) (credentials.TransportCredentials, credentials.TransportCredentials) {
	certificates := httptest.NewUnstartedServer(nil)
	certificates.StartTLS()
	t.Cleanup(certificates.Close)

	roots := x509.NewCertPool()
	roots.AddCert(certificates.Certificate())

	server := credentials.NewTLS(&tls.Config{Certificates: certificates.TLS.Certificates, MinVersion: tls.VersionTLS12})
	client := credentials.NewTLS(&tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12})

	return server, client
}

func newConnectionTestServer(t *testing.T) *connectionTestServer {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	creds, _ := testCredentials(t)

	s := &connectionTestServer{
		address: listener.Addr().String(),
		health:  health.NewServer(),
		server:  grpc.NewServer(grpc.Creds(creds)),
	}

	pbHealth.RegisterHealthServer(s.server, s.health)

	go func() {
		_ = s.server.Serve(listener)
	}()

	t.Cleanup(s.server.Stop)

	return s
}

// connectionTestDialer dials the given addresses one after the other, and counts
type connectionTestDialer struct {
	t *testing.T

	addresses []string
	ttl       time.Duration

	conns []*grpc.ClientConn
}

func (d *connectionTestDialer) dial(_ context.Context) (*grpc.ClientConn, time.Duration, error) {
	address := d.addresses[min(len(d.conns), len(d.addresses)-1)]

	_, creds := testCredentials(d.t)

	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(creds))
	if err != nil {
		return nil, 0, err
	}

	d.t.Cleanup(func() {
		_ = conn.Close()
	})

	d.conns = append(d.conns, conn)

	return conn, d.ttl, nil
}

func newConnectionTestDialer(t *testing.T, addresses ...string) *connectionTestDialer {
	return &connectionTestDialer{t: t, addresses: addresses, ttl: time.Hour}
}

func waitForState(t *testing.T, conn *grpc.ClientConn, state connectivity.State) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	for conn.GetState() != state {
		require.True(t, conn.WaitForStateChange(ctx, conn.GetState()), "connection did not reach %s, it is %s", state, conn.GetState())
	}
}

func Test_Connection_Cached(t *testing.T) {
	s := newConnectionTestServer(t)
	d := newConnectionTestDialer(t, s.address)

	c := NewConnection(d.dial)

	require.NoError(t, c.Init(context.Background()))

	first, err := c.Get(context.Background())
	require.NoError(t, err)

	second, ttl, err := c.GetWithTTL(context.Background())
	require.NoError(t, err)

	require.Same(t, first, second)
	require.Greater(t, ttl, time.Minute)
	require.Len(t, d.conns, 1)
}

func Test_Connection_DialError(t *testing.T) {
	c := NewConnection(func(ctx context.Context) (*grpc.ClientConn, time.Duration, error) {
		return nil, 0, errors.Errorf("no address")
	})

	_, err := c.Get(context.Background())
	require.EqualError(t, err, "no address")
}

func Test_Connection_Reset(t *testing.T) {
	s := newConnectionTestServer(t)
	d := newConnectionTestDialer(t, s.address)

	c := NewConnection(d.dial)

	first, err := c.Get(context.Background())
	require.NoError(t, err)

	t.Run("Unknown connection is ignored", func(t *testing.T) {
		_, creds := testCredentials(t)

		other, err := grpc.NewClient(s.address, grpc.WithTransportCredentials(creds))
		require.NoError(t, err)
		defer other.Close()

		c.Reset(other)
		c.Reset(nil)

		current, err := c.Get(context.Background())
		require.NoError(t, err)
		require.Same(t, first, current)
	})

	t.Run("Current connection is replaced", func(t *testing.T) {
		c.Reset(first)

		second, err := c.Get(context.Background())
		require.NoError(t, err)
		require.NotSame(t, first, second)
		require.Len(t, d.conns, 2)

		// It never connected, so nothing is in flight and it is closed at once
		require.Equal(t, connectivity.Shutdown, first.GetState())
	})

	t.Run("Replaced connection is ignored", func(t *testing.T) {
		c.Reset(first)

		current, err := c.Get(context.Background())
		require.NoError(t, err)
		require.Same(t, d.conns[1], current)
		require.Len(t, d.conns, 2)
	})
}

func Test_Connection_Expired(t *testing.T) {
	s := newConnectionTestServer(t)
	d := newConnectionTestDialer(t, s.address)
	d.ttl = 50 * time.Millisecond

	c := NewConnection(d.dial)

	first, err := c.Get(context.Background())
	require.NoError(t, err)

	time.Sleep(2 * d.ttl)

	second, err := c.Get(context.Background())
	require.NoError(t, err)

	require.NotSame(t, first, second)
	require.Equal(t, connectivity.Shutdown, first.GetState(), "the expired connection is closed")
}

func Test_Connection_NotCached(t *testing.T) {
	s := newConnectionTestServer(t)
	d := newConnectionTestDialer(t, s.address)
	d.ttl = 0

	c := NewConnection(d.dial)

	first, err := c.Get(context.Background())
	require.NoError(t, err)

	second, err := c.Get(context.Background())
	require.NoError(t, err)

	require.NotSame(t, first, second)
	require.NotEqual(t, connectivity.Shutdown, first.GetState(), "the caller owns the connection")
}

func Test_Connection_Drain(t *testing.T) {
	s := newConnectionTestServer(t)
	d := newConnectionTestDialer(t, s.address)

	c := NewConnection(d.dial, func(in *ConnectionOptions) {
		in.FailureDrain = 300 * time.Millisecond
	})

	first, err := c.Get(context.Background())
	require.NoError(t, err)

	// Connect
	require.NoError(t, HealthCheck(context.Background(), first))
	waitForState(t, first, connectivity.Ready)

	c.Reset(first)

	// The calls in flight can finish on the connected one
	require.Equal(t, connectivity.Ready, first.GetState())
	require.NoError(t, HealthCheck(context.Background(), first))

	waitForState(t, first, connectivity.Shutdown)
}

func Test_Connection_Failed(t *testing.T) {
	s := newConnectionTestServer(t)

	for name, tc := range map[string]struct {
		err      error
		replaced bool
	}{
		"Unavailable":       {err: status.Error(codes.Unavailable, "down"), replaced: true},
		"Internal":          {err: status.Error(codes.Internal, "broken"), replaced: true},
		"DeadlineExceeded":  {err: status.Error(codes.DeadlineExceeded, "slow"), replaced: true},
		"Wrapped":           {err: errors.Wrapf(status.Error(codes.Unavailable, "down"), "call"), replaced: true},
		"OK":                {err: nil},
		"PermissionDenied":  {err: status.Error(codes.PermissionDenied, "denied")},
		"Unauthenticated":   {err: status.Error(codes.Unauthenticated, "no token")},
		"NotFound":          {err: status.Error(codes.NotFound, "missing")},
		"InvalidArgument":   {err: status.Error(codes.InvalidArgument, "invalid")},
		"AlreadyExists":     {err: status.Error(codes.AlreadyExists, "exists")},
		"Canceled":          {err: status.Error(codes.Canceled, "canceled")},
		"Unknown":           {err: errors.Errorf("some error")},
		"ResourceExhausted": {err: status.Error(codes.ResourceExhausted, "limit")},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tc.replaced, IsConnectionFailure(tc.err))

			d := newConnectionTestDialer(t, s.address)

			c := NewConnection(d.dial, func(in *ConnectionOptions) {
				in.FailureMinAge = 0
			})

			first, err := c.Get(context.Background())
			require.NoError(t, err)

			require.Equal(t, tc.replaced, c.Failed(first, tc.err))

			current, err := c.Get(context.Background())
			require.NoError(t, err)

			if tc.replaced {
				require.NotSame(t, first, current)
			} else {
				require.Same(t, first, current)
			}
		})
	}

	t.Run("New connection is kept", func(t *testing.T) {
		d := newConnectionTestDialer(t, s.address)

		c := NewConnection(d.dial, func(in *ConnectionOptions) {
			in.FailureMinAge = 200 * time.Millisecond
		})

		first, err := c.Get(context.Background())
		require.NoError(t, err)

		// A target which is down fails every call: they do not dial each time
		for i := 0; i < 10; i++ {
			require.False(t, c.Failed(first, status.Error(codes.Unavailable, "down")))
		}

		current, err := c.Get(context.Background())
		require.NoError(t, err)
		require.Same(t, first, current)

		time.Sleep(250 * time.Millisecond)

		require.True(t, c.Failed(first, status.Error(codes.Unavailable, "down")))
		require.False(t, c.Failed(first, status.Error(codes.Unavailable, "down")), "already replaced")

		require.Len(t, d.conns, 1, "the next connection is created when it is asked for")
	})

	t.Run("Unknown connection is ignored", func(t *testing.T) {
		d := newConnectionTestDialer(t, s.address)

		c := NewConnection(d.dial, func(in *ConnectionOptions) {
			in.FailureMinAge = 0
		})

		require.False(t, c.Failed(nil, status.Error(codes.Unavailable, "down")))
	})
}

func Test_Connection_Check(t *testing.T) {
	t.Run("Serving", func(t *testing.T) {
		s := newConnectionTestServer(t)
		d := newConnectionTestDialer(t, s.address)

		c := NewConnection(d.dial)

		first, err := c.Get(context.Background())
		require.NoError(t, err)

		require.NoError(t, c.Check(context.Background(), first))

		current, err := c.Get(context.Background())
		require.NoError(t, err)
		require.Same(t, first, current)
	})

	t.Run("Not serving replaces always", func(t *testing.T) {
		notReady := newConnectionTestServer(t)
		notReady.health.SetServingStatus("", pbHealth.HealthCheckResponse_NOT_SERVING)

		ready := newConnectionTestServer(t)

		d := newConnectionTestDialer(t, notReady.address, ready.address)

		// A failed health check does not wait for the age of the connection
		c := NewConnection(d.dial, func(in *ConnectionOptions) {
			in.FailureMinAge = time.Hour
		})

		first, err := c.Get(context.Background())
		require.NoError(t, err)

		require.Error(t, c.Check(context.Background(), first))

		second, err := c.Get(context.Background())
		require.NoError(t, err)
		require.NotSame(t, first, second)
		require.Equal(t, ready.address, second.Target())

		require.NoError(t, c.Check(context.Background(), second))

		current, err := c.Get(context.Background())
		require.NoError(t, err)
		require.Same(t, second, current)
	})

	t.Run("Unknown status replaces", func(t *testing.T) {
		s := newConnectionTestServer(t)
		s.health.SetServingStatus("", pbHealth.HealthCheckResponse_UNKNOWN)

		d := newConnectionTestDialer(t, s.address)

		c := NewConnection(d.dial)

		first, err := c.Get(context.Background())
		require.NoError(t, err)

		require.Error(t, c.Check(context.Background(), first))
		require.Len(t, d.conns, 1)

		_, err = c.Get(context.Background())
		require.NoError(t, err)
		require.Len(t, d.conns, 2)
	})

	t.Run("Stopped replaces", func(t *testing.T) {
		s := newConnectionTestServer(t)
		d := newConnectionTestDialer(t, s.address)

		c := NewConnection(d.dial)

		first, err := c.Get(context.Background())
		require.NoError(t, err)

		require.NoError(t, c.Check(context.Background(), first))

		s.server.Stop()

		err = c.Check(context.Background(), first)
		require.Error(t, err)
		require.Equal(t, codes.Unavailable, status.Code(err))

		second, err := c.Get(context.Background())
		require.NoError(t, err)
		require.NotSame(t, first, second)
	})
}
