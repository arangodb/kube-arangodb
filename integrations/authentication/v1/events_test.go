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

package v1

import (
	"context"
	"encoding/json"
	goHttp "net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	adbDriverV2 "github.com/arangodb/go-driver/v2/arangodb"
	adbDriverV2Connection "github.com/arangodb/go-driver/v2/connection"

	pbAuthenticationV1 "github.com/arangodb/kube-arangodb/integrations/authentication/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	utilConstantsContext "github.com/arangodb/kube-arangodb/pkg/util/constants/context"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
	"github.com/arangodb/kube-arangodb/pkg/util/tests"
	utilToken "github.com/arangodb/kube-arangodb/pkg/util/token"
)

func Test_Events_Tokens(t *testing.T) {
	directory := tests.NewTokenManager(t)
	secret := tests.GenerateJWTToken()
	directory.Set(t, secret)

	ctx := utilConstantsContext.ArangoDBClientCache.Set(t.Context(), cache.NewObject(tests.TestArangoClientCacheFunc(t)))

	s, err := newInternal(ctx, NewConfiguration().With(func(c Configuration) Configuration {
		c.Path = directory.Path()
		c.TTL = 0
		return c
	}))
	require.NoError(t, err)

	validate := func(t *testing.T, token string, valid bool) {
		resp, err := s.Validate(context.Background(), &pbAuthenticationV1.ValidateRequest{Token: token})
		require.NoError(t, err)
		require.Equal(t, valid, resp.GetIsValid())
	}

	t.Run("Valid", func(t *testing.T) {
		out := fipsLogger.Capture(t, true)

		resp, err := s.CreateToken(context.Background(), &pbAuthenticationV1.CreateTokenRequest{User: util.NewType("alice")})
		require.NoError(t, err)
		validate(t, resp.GetToken(), true)

		require.Equal(t, []string{"authentication: Token created", "authentication: Token validated"}, out.Events(t))
		require.NotContains(t, out.String(), resp.GetToken())

		for _, record := range out.EventRecords(t) {
			require.Equal(t, "alice", record["user"])
		}
	})

	t.Run("Invalid", func(t *testing.T) {
		out := fipsLogger.Capture(t, true)
		validate(t, "invalid-secret-token", false)

		require.Equal(t, []string{"authentication: Token validation failed", "violations: Invalid token"}, out.Events(t))
		require.NotContains(t, out.String(), "invalid-secret-token")
	})

	t.Run("Path restricted", func(t *testing.T) {
		token := secret.Sign(t, utilToken.WithDefaultClaims(), utilToken.WithServerID("exporter"),
			utilToken.WithAllowedPaths("/_admin/statistics"))

		out := fipsLogger.Capture(t, true)
		validate(t, token, false)

		require.Equal(t, []string{"authentication: Token validation failed"}, out.Events(t))
	})

	t.Run("Disabled", func(t *testing.T) {
		out := fipsLogger.Capture(t, false)
		validate(t, "invalid-secret-token", false)

		require.Empty(t, out.Events(t))
	})
}

func Test_Events_Login(t *testing.T) {
	const password, token = "secret-password", "secret-token"

	for name, tc := range map[string]struct {
		http   int
		code   codes.Code
		events []string
	}{
		"Accepted": {
			http:   goHttp.StatusOK,
			events: []string{"authentication: Login succeeded"},
		},
		"Rejected": {
			http:   goHttp.StatusUnauthorized,
			code:   codes.Unauthenticated,
			events: []string{"authentication: Login failed, invalid credentials", "violations: Login rejected"},
		},
		"Unexpected": {
			http:   goHttp.StatusServiceUnavailable,
			code:   codes.Internal,
			events: []string{"authentication: Login failed"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(goHttp.HandlerFunc(func(w goHttp.ResponseWriter, _ *goHttp.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.http)
				_ = json.NewEncoder(w).Encode(map[string]string{"jwt": token})
			}))
			defer server.Close()

			s := &implementation{
				userClient: cache.NewObject(func(context.Context) (adbDriverV2.Client, time.Duration, error) {
					return adbDriverV2.NewClient(adbDriverV2Connection.NewHttpConnection(adbDriverV2Connection.HttpConfiguration{
						Endpoint:    adbDriverV2Connection.NewRoundRobinEndpoints([]string{server.URL}),
						ContentType: adbDriverV2Connection.ApplicationJSON,
					})), time.Minute, nil
				}),
			}

			out := fipsLogger.Capture(t, true)

			_, err := s.Login(t.Context(), &pbAuthenticationV1.LoginRequest{
				Credentials: &pbAuthenticationV1.LoginRequestCredentials{Username: "alice", Password: password},
			})
			require.Equal(t, tc.code, status.Code(err))

			require.Equal(t, tc.events, out.Events(t))
			require.NotContains(t, out.String(), password)
			require.NotContains(t, out.String(), token)

			for _, record := range out.EventRecords(t) {
				require.Equal(t, "alice", record["user"])
			}
		})
	}
}

func Test_Events_CreateToken_NotAuthenticated(t *testing.T) {
	out := fipsLogger.Capture(t, true)

	_, err := (&rbac{}).CreateToken(t.Context(), &pbAuthenticationV1.CreateTokenRequest{User: util.NewType("alice")})
	require.Equal(t, codes.Unauthenticated, status.Code(err))

	require.Equal(t, []string{"violations: Token creation rejected, the caller is not authenticated"}, out.Events(t))
}
