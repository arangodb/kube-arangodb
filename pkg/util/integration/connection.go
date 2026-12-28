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

package integration

import (
	"context"
	"crypto/tls"
	"fmt"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"k8s.io/client-go/kubernetes"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
	"github.com/arangodb/kube-arangodb/pkg/deployment/pod"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	ugrpc "github.com/arangodb/kube-arangodb/pkg/util/grpc"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authentication"
	utilToken "github.com/arangodb/kube-arangodb/pkg/util/token"
	utilTokenLoader "github.com/arangodb/kube-arangodb/pkg/util/token/loader"
)

// ClientCache is the cached client of the central integration service, which follows its connection
type ClientCache[T any] interface {
	cache.Object[T]

	// Failed reports the error of a call on the client. The connection of the client is replaced if the service
	// did not answer, or does not report itself as serving. Returns true if the connection got replaced.
	Failed(ctx context.Context, err error) bool
}

// NewIntegrationClientCache returns the client of the central integration service. The client is created again
// when its connection is replaced.
func NewIntegrationClientCache[T any](in func(cc grpc.ClientConnInterface) T) ClientCache[T] {
	return NewClientCache(NewIntegrationConnectionCache(), in)
}

// NewClientCache returns the client which uses the connection
func NewClientCache[T any](conn ugrpc.Connection, in func(cc grpc.ClientConnInterface) T) ClientCache[T] {
	return &clientCache[T]{conn: conn, in: in}
}

type clientCache[T any] struct {
	lock sync.Mutex

	conn ugrpc.Connection
	in   func(cc grpc.ClientConnInterface) T

	current *grpc.ClientConn
	client  T
}

func (c *clientCache[T]) Init(ctx context.Context) error {
	_, err := c.Get(ctx)
	return err
}

func (c *clientCache[T]) Get(ctx context.Context) (T, error) {
	client, _, err := c.GetWithTTL(ctx)
	return client, err
}

func (c *clientCache[T]) GetWithTTL(ctx context.Context) (T, time.Duration, error) {
	c.lock.Lock()
	defer c.lock.Unlock()

	conn, ttl, err := c.conn.GetWithTTL(ctx)
	if err != nil {
		return util.Default[T](), 0, err
	}

	if c.current != conn {
		c.current = conn
		c.client = c.in(conn)
	}

	return c.client, ttl, nil
}

func (c *clientCache[T]) Failed(ctx context.Context, err error) bool {
	if err == nil {
		return false
	}

	c.lock.Lock()
	conn := c.current
	c.lock.Unlock()

	if conn == nil {
		return false
	}

	if c.conn.Failed(conn, err) {
		return true
	}

	// The error does not tell if the service is fine, like the one of a service which lost its database. Ask the
	// service: a failed health check always replaces the connection.
	return c.conn.Check(ctx, conn) != nil
}

// NewIntegrationConnectionCache returns the connection to the central integration service. The address is a
// Kubernetes Service, so the connection is replaced when the Pod it reached stops answering.
func NewIntegrationConnectionCache(opts ...grpc.DialOption) ugrpc.Connection {
	return ugrpc.NewConnection(func(ctx context.Context) (*grpc.ClientConn, time.Duration, error) {
		conn, err := NewIntegrationConnection(opts...)
		if err != nil {
			return nil, 0, err
		}

		return conn, time.Hour, nil
	})
}

func NewIntegrationConnection(opts ...grpc.DialOption) (*grpc.ClientConn, error) {
	addr, ok := utilConstants.CENTRAL_INTEGRATION_SERVICE_ADDRESS.Lookup()
	if !ok {
		return nil, errors.Errorf("Integration Service Address not found")
	}

	if v, ok := utilConstants.CENTRAL_INTEGRATION_SECURED.Lookup(); ok && v == "true" {
		opts = append(opts, grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
			InsecureSkipVerify: true,
		})))
	} else {
		opts = append(opts, grpc.WithTransportCredentials(insecure.NewCredentials()))
	}

	opts = append(opts, authentication.NewInterceptorClientOptions(authentication.NewEnvAuthentication())...)
	opts = append(opts, ugrpc.DefaultDialOptions()...)

	return grpc.NewClient(addr, opts...)
}

func NewIntegrationConnectionFromDeployment(client kubernetes.Interface, depl *api.ArangoDeployment, mods ...util.ModR[utilToken.Claims]) (*grpc.ClientConn, bool, error) {
	spec := depl.GetAcceptedSpec()

	if !depl.Status.Conditions.IsTrue(api.ConditionTypeGatewaySidecarEnabled) {
		return nil, false, nil
	}

	auth := cache.NewObject[utilToken.Secret](utilTokenLoader.SecretCacheSecretAPI(client.CoreV1().Secrets(depl.GetNamespace()), pod.JWTSecretFolder(depl.GetName()), 15*time.Second))

	var opts []grpc.DialOption

	if spec.IsSecure() {
		opts = append(opts, grpc.WithTransportCredentials(credentials.NewTLS(&tls.Config{
			InsecureSkipVerify: true,
		})))
	} else {
		opts = append(opts, grpc.WithTransportCredentials(insecure.NewCredentials()))
	}
	opts = append(opts, authentication.NewInterceptorClientOptions(authentication.NewSecretAuthentication(auth, mods...))...)
	opts = append(opts, ugrpc.DefaultDialOptions()...)

	con, err := grpc.NewClient(fmt.Sprintf("%s:%d", k8sutil.CreateSidecarClientServiceName(depl.GetName()), shared.InternalSidecarContainerPortGRPC), opts...)
	if err != nil {
		return nil, false, err
	}

	return con, true, nil
}
