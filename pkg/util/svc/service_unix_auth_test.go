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

package svc

import (
	"context"
	"fmt"
	"net"
	goHttp "net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	pbPongV1 "github.com/arangodb/kube-arangodb/integrations/pong/v1/definition"
	pbSharedV1 "github.com/arangodb/kube-arangodb/integrations/shared/v1/definition"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
	utilToken "github.com/arangodb/kube-arangodb/pkg/util/token"
	utilTokenLoader "github.com/arangodb/kube-arangodb/pkg/util/token/loader"
)

// Test_Service_AuthenticateUnix covers the unix socket of a service which has an authenticator: by default
// the socket is trusted (every caller passes), with AuthenticateUnix it enforces the authenticator, so a
// request forwarded by the HTTP gateway onto the socket needs the caller's token while the in-process
// clients (Dial) pass with the server token.
func Test_Service_AuthenticateUnix(t *testing.T) {
	secretDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(secretDir, utilConstants.ActiveJWTKey), []byte("unit-test-cluster-jwt-secret"), 0o600))

	secret, err := utilTokenLoader.LoadSecretSetFromDirectory(secretDir)
	require.NoError(t, err)

	serverToken, err := secret.Sign(utilToken.NewClaims().With(utilToken.WithDefaultClaims(), utilToken.WithServerID("kube-arangodb")))
	require.NoError(t, err)

	userToken, err := secret.Sign(utilToken.NewClaims().With(utilToken.WithDefaultClaims(), utilToken.WithUsername("root")))
	require.NoError(t, err)

	otherDir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(otherDir, utilConstants.ActiveJWTKey), []byte("some-other-secret"), 0o600))

	otherSecret, err := utilTokenLoader.LoadSecretSetFromDirectory(otherDir)
	require.NoError(t, err)

	foreignToken, err := otherSecret.Sign(utilToken.NewClaims().With(utilToken.WithDefaultClaims(), utilToken.WithServerID("kube-arangodb")))
	require.NoError(t, err)

	start := func(t *testing.T, mod func(cfg *Configuration)) (Service, ServiceStarter) {
		dir := t.TempDir()

		cfg := Configuration{
			Address: "127.0.0.1:0",
			Unix:    filepath.Join(dir, "data.sock"),
			Gateway: &ConfigurationGateway{
				Address: "127.0.0.1:0",
			},
			Authenticator: authenticator.Required(authenticator.NewJWTAuthentication(secretDir)),
		}

		mod(&cfg)

		h, err := NewService(cfg, newPongHandler())
		require.NoError(t, err)

		ctx, c := context.WithCancel(context.Background())

		st := h.Start(ctx)

		t.Cleanup(func() {
			c()
			require.NoError(t, st.Wait())
		})

		return h, st
	}

	// gatewayStatus calls the service through its HTTP gateway, which forwards the request onto the unix socket.
	gatewayStatus := func(t *testing.T, st ServiceStarter, authorization string) int {
		req, err := goHttp.NewRequestWithContext(context.Background(), goHttp.MethodGet, fmt.Sprintf("http://%s/_integration/pong/v1/ping", st.HTTPAddress()), nil)
		require.NoError(t, err)

		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}

		resp, err := goHttp.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()

		return resp.StatusCode
	}

	// unixCode calls the service on the unix socket directly, without any credentials.
	unixCode := func(t *testing.T, st ServiceStarter) codes.Code {
		conn, err := grpc.NewClient("passthrough:///unix", grpc.WithTransportCredentials(insecure.NewCredentials()),
			grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", st.Unix())
			}))
		require.NoError(t, err)
		defer conn.Close()

		_, err = pbPongV1.NewPongV1Client(conn).Ping(context.Background(), &pbSharedV1.Empty{})

		return status.Code(err)
	}

	t.Run("Trusted by default", func(t *testing.T) {
		h, st := start(t, func(cfg *Configuration) {})

		require.Equal(t, codes.OK, unixCode(t, st))
		require.Equal(t, goHttp.StatusOK, gatewayStatus(t, st, ""))

		conn, err := h.Dial()
		require.NoError(t, err)
		defer conn.Close()

		_, err = pbPongV1.NewPongV1Client(conn).Ping(context.Background(), &pbSharedV1.Empty{})
		require.NoError(t, err)
	})

	t.Run("Enforced", func(t *testing.T) {
		h, st := start(t, func(cfg *Configuration) {
			cfg.AuthenticateUnix = true
			cfg.ServerToken = serverToken
		})

		t.Run("A caller without credentials is rejected on the socket", func(t *testing.T) {
			require.Equal(t, codes.Unauthenticated, unixCode(t, st))
		})

		t.Run("A gateway request without a token is rejected", func(t *testing.T) {
			require.Equal(t, goHttp.StatusUnauthorized, gatewayStatus(t, st, ""))
		})

		t.Run("A gateway request with a token of another secret is rejected", func(t *testing.T) {
			require.Equal(t, goHttp.StatusUnauthorized, gatewayStatus(t, st, "bearer "+foreignToken))
		})

		t.Run("A gateway request passes with the caller token", func(t *testing.T) {
			// The gateway forwards the Authorization header onto the socket exactly once: two values would
			// not be accepted as an identity.
			require.Equal(t, goHttp.StatusOK, gatewayStatus(t, st, "bearer "+userToken))
		})

		t.Run("An in-process client passes with the server token", func(t *testing.T) {
			conn, err := h.Dial()
			require.NoError(t, err)
			defer conn.Close()

			_, err = pbPongV1.NewPongV1Client(conn).Ping(context.Background(), &pbSharedV1.Empty{})
			require.NoError(t, err)
		})
	})

	t.Run("Enforced without a server token", func(t *testing.T) {
		h, _ := start(t, func(cfg *Configuration) {
			cfg.AuthenticateUnix = true
		})

		conn, err := h.Dial()
		require.NoError(t, err)
		defer conn.Close()

		_, err = pbPongV1.NewPongV1Client(conn).Ping(context.Background(), &pbSharedV1.Empty{})
		require.Equal(t, codes.Unauthenticated, status.Code(err))
	})
}
