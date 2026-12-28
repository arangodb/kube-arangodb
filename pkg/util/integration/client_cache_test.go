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
	"crypto/x509"
	"net"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/health"
	pbHealth "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/status"

	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	ugrpc "github.com/arangodb/kube-arangodb/pkg/util/grpc"
)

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

func newHealthServer(t *testing.T) (string, *health.Server) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)

	creds, _ := testCredentials(t)

	h := health.NewServer()
	s := grpc.NewServer(grpc.Creds(creds))

	pbHealth.RegisterHealthServer(s, h)

	go func() {
		_ = s.Serve(listener)
	}()

	t.Cleanup(s.Stop)

	return listener.Addr().String(), h
}

// testClient remembers the connection it was created for
type testClient struct {
	conn grpc.ClientConnInterface
}

func newTestClientCache(t *testing.T, minAge time.Duration, addresses ...string) (ClientCache[*testClient], *int) {
	dials := new(int)

	conn := ugrpc.NewConnection(func(ctx context.Context) (*grpc.ClientConn, time.Duration, error) {
		address := addresses[min(*dials, len(addresses)-1)]
		*dials++

		_, creds := testCredentials(t)

		c, err := grpc.NewClient(address, grpc.WithTransportCredentials(creds))
		if err != nil {
			return nil, 0, err
		}

		t.Cleanup(func() {
			_ = c.Close()
		})

		return c, time.Hour, nil
	}, func(in *ugrpc.ConnectionOptions) {
		in.FailureMinAge = minAge
	})

	return NewClientCache(conn, func(cc grpc.ClientConnInterface) *testClient {
		return &testClient{conn: cc}
	}), dials
}

func Test_ClientCache(t *testing.T) {
	t.Run("Client is reused", func(t *testing.T) {
		address, _ := newHealthServer(t)

		c, dials := newTestClientCache(t, 0, address)

		require.NoError(t, c.Init(context.Background()))

		first, err := c.Get(context.Background())
		require.NoError(t, err)

		second, ttl, err := c.GetWithTTL(context.Background())
		require.NoError(t, err)

		require.Same(t, first, second)
		require.Greater(t, ttl, time.Minute)
		require.Equal(t, 1, *dials)
	})

	t.Run("Nothing failed", func(t *testing.T) {
		address, _ := newHealthServer(t)

		c, dials := newTestClientCache(t, 0, address)

		require.False(t, c.Failed(context.Background(), status.Error(codes.Unavailable, "down")), "no connection yet")

		_, err := c.Get(context.Background())
		require.NoError(t, err)

		require.False(t, c.Failed(context.Background(), nil))
		require.Equal(t, 1, *dials)
	})

	t.Run("Service did not answer", func(t *testing.T) {
		address, _ := newHealthServer(t)

		c, dials := newTestClientCache(t, 0, address)

		first, err := c.Get(context.Background())
		require.NoError(t, err)

		require.True(t, c.Failed(context.Background(), status.Error(codes.Unavailable, "down")))

		second, err := c.Get(context.Background())
		require.NoError(t, err)

		require.NotSame(t, first, second, "the client follows the connection")
		require.NotSame(t, first.conn, second.conn)
		require.Equal(t, 2, *dials)
	})

	t.Run("Service answered and is serving", func(t *testing.T) {
		address, _ := newHealthServer(t)

		c, dials := newTestClientCache(t, 0, address)

		first, err := c.Get(context.Background())
		require.NoError(t, err)

		for _, err := range []error{
			status.Error(codes.PermissionDenied, "denied"),
			status.Error(codes.NotFound, "missing"),
			errors.Errorf("some error"),
		} {
			require.False(t, c.Failed(context.Background(), err))
		}

		second, err := c.Get(context.Background())
		require.NoError(t, err)

		require.Same(t, first, second)
		require.Equal(t, 1, *dials)
	})

	t.Run("Service answered, but is not serving", func(t *testing.T) {
		notReady, h := newHealthServer(t)
		h.SetServingStatus("", pbHealth.HealthCheckResponse_NOT_SERVING)

		ready, _ := newHealthServer(t)

		// The failed health check does not wait for the age of the connection
		c, dials := newTestClientCache(t, time.Hour, notReady, ready)

		first, err := c.Get(context.Background())
		require.NoError(t, err)

		// The error of a service which lost its database does not tell that the Pod is not ready
		require.True(t, c.Failed(context.Background(), errors.Errorf("some error")))

		second, err := c.Get(context.Background())
		require.NoError(t, err)

		require.NotSame(t, first, second)
		require.Equal(t, 2, *dials)

		// The new one reached the ready service, and is kept
		require.False(t, c.Failed(context.Background(), errors.Errorf("some error")))
		require.Equal(t, 2, *dials)
	})
}
