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

package grpc_test

import (
	"context"
	"crypto/tls"
	"os"
	"path"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbImplPongV1 "github.com/arangodb/kube-arangodb/integrations/pong/v1"
	pbPongV1 "github.com/arangodb/kube-arangodb/integrations/pong/v1/definition"
	pbSharedV1 "github.com/arangodb/kube-arangodb/integrations/shared/v1/definition"
	ugrpc "github.com/arangodb/kube-arangodb/pkg/util/grpc"
	ktls "github.com/arangodb/kube-arangodb/pkg/util/k8sutil/tls"
	"github.com/arangodb/kube-arangodb/pkg/util/svc"
	"github.com/arangodb/kube-arangodb/pkg/util/svc/authenticator"
)

const testToken = "control-channel-token"

// startTokenService serves the Pong service behind a token authenticator, over TLS when secured.
func startTokenService(t *testing.T, ctx context.Context, secured bool) string {
	cfg := svc.Configuration{
		Address:       "127.0.0.1:0",
		Authenticator: authenticator.Required(authenticator.NewTokenAuthenticator(testToken)),
	}

	if secured {
		caCert, caPriv, err := ktls.CreateTLSCACertificate("testing")
		require.NoError(t, err)

		cert, priv, err := ktls.CreateTLSServerCertificate(caCert, caPriv, ktls.KeyfileInput{AltNames: []string{"127.0.0.1"}})
		require.NoError(t, err)

		keyfile := path.Join(t.TempDir(), "tls.keyfile")
		require.NoError(t, os.WriteFile(keyfile, []byte(ktls.AsKeyfile(cert, priv)), 0600))

		cfg.TLSOptions = ktls.NewKeyfileTLSConfig(keyfile)
	}

	pong, err := pbImplPongV1.New()
	require.NoError(t, err)

	s, err := svc.NewService(cfg, pong)
	require.NoError(t, err)

	return s.Start(ctx).Address()
}

// Test_NewOptionalTLSGRPCConn asserts the optional-TLS dialer talks TLS to a TLS listener that requires
// credentials - so a token is not sent in cleartext to a secured endpoint - and still reaches a plain one.
func Test_NewOptionalTLSGRPCConn(t *testing.T) {
	ctx, c := context.WithCancel(context.Background())
	defer c()

	insecureTLS := &tls.Config{InsecureSkipVerify: true}

	t.Run("TLS listener requiring a token is reached over TLS with the token", func(t *testing.T) {
		addr := startTokenService(t, ctx, true)

		conn, err := ugrpc.NewOptionalTLSGRPCConn(ctx, addr, insecureTLS, ugrpc.TokenAuthInterceptors(testToken)...)
		require.NoError(t, err)
		defer conn.Close()

		_, err = pbPongV1.NewPongV1Client(conn).Ping(ctx, &pbSharedV1.Empty{})
		require.NoError(t, err)

		// The connection in use is the TLS one: a plain client cannot talk to this listener at all.
		plain, err := ugrpc.NewGRPCConn(addr, ugrpc.TokenAuthInterceptors(testToken)...)
		require.NoError(t, err)
		defer plain.Close()

		_, err = pbPongV1.NewPongV1Client(plain).Ping(ctx, &pbSharedV1.Empty{})
		require.Error(t, err)
		require.Equal(t, codes.Unavailable, status.Code(err))
	})

	t.Run("TLS listener with a wrong token is an error, not a plaintext retry", func(t *testing.T) {
		addr := startTokenService(t, ctx, true)

		_, err := ugrpc.NewOptionalTLSGRPCConn(ctx, addr, insecureTLS, ugrpc.TokenAuthInterceptors("wrong")...)
		require.Error(t, err)
		require.Equal(t, codes.Unauthenticated, status.Code(err))
	})

	t.Run("plain listener is still reachable", func(t *testing.T) {
		addr := startTokenService(t, ctx, false)

		conn, err := ugrpc.NewOptionalTLSGRPCConn(ctx, addr, insecureTLS, ugrpc.TokenAuthInterceptors(testToken)...)
		require.NoError(t, err)
		defer conn.Close()

		_, err = pbPongV1.NewPongV1Client(conn).Ping(ctx, &pbSharedV1.Empty{})
		require.NoError(t, err)
	})
}
