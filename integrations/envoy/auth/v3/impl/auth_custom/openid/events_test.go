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

package openid

import (
	"context"
	goHttp "net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	pbEnvoyAuthV3 "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	pbImplEnvoyAuthV3Shared "github.com/arangodb/kube-arangodb/integrations/envoy/auth/v3/shared"
	platformAuthenticationApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1/authentication"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

func Test_Events_LoginFailed(t *testing.T) {
	server := httptest.NewServer(goHttp.HandlerFunc(func(w goHttp.ResponseWriter, _ *goHttp.Request) {
		w.WriteHeader(goHttp.StatusBadRequest)
	}))
	defer server.Close()

	u, err := url.ParseRequestURI(platformAuthenticationApi.OpenIDRedirectURL + "?code=secret-code")
	require.NoError(t, err)

	request := &pbEnvoyAuthV3.CheckRequest{
		Attributes: &pbEnvoyAuthV3.AttributeContext{
			Request: &pbEnvoyAuthV3.AttributeContext_Request{
				Http: &pbEnvoyAuthV3.AttributeContext_HttpRequest{Path: u.String()},
			},
		},
	}

	out := fipsLogger.Capture(t, true)

	cfg := oauth2.Config{Endpoint: oauth2.Endpoint{TokenURL: server.URL}}
	require.Error(t, (&impl{}).handleOpenIDResponse(t.Context(), request, u, cfg, platformAuthenticationApi.OpenID{}))

	require.Equal(t, []string{"authentication: Gateway login failed"}, out.Events(t))
	require.NotContains(t, out.String(), "secret-code")
}

type sessions map[string]*Session

func (s sessions) Put(_ context.Context, _ time.Time, obj *Session) (string, error) {
	return "", errors.Errorf("Not implemented")
}

func (s sessions) Get(_ context.Context, key string) (*Session, bool, time.Duration, error) {
	v, ok := s[key]

	return v, ok, time.Minute, nil
}

func (s sessions) Invalidate(context.Context, string) (bool, error) {
	return false, nil
}

func Test_Events_Session(t *testing.T) {
	i := &impl{session: sessions{
		"secret-valid":   {Username: "alice", Token: oauth2.Token{AccessToken: "secret-token"}},
		"secret-expired": {Username: "alice", Token: oauth2.Token{AccessToken: "secret-token", Expiry: time.Now().Add(-time.Hour)}},
	}}

	for key, events := range map[string][]string{
		"secret-valid":   nil,
		"secret-expired": {"session-management: Session expired"},
		"secret-unknown": {"session-management: Session not found or ended"},
	} {
		t.Run(key, func(t *testing.T) {
			request := &pbEnvoyAuthV3.CheckRequest{
				Attributes: &pbEnvoyAuthV3.AttributeContext{
					Request: &pbEnvoyAuthV3.AttributeContext_Request{
						Http: &pbEnvoyAuthV3.AttributeContext_HttpRequest{
							Headers: map[string]string{"cookie": platformAuthenticationApi.OpenIDJWTSessionID + "=" + key},
						},
					},
				},
			}

			out := fipsLogger.Capture(t, true)

			var current pbImplEnvoyAuthV3Shared.Response
			require.NoError(t, i.handleOpenIDAuthentication(t.Context(), request, &current, oauth2.Config{}, platformAuthenticationApi.OpenID{}))

			require.Equal(t, events, out.Events(t))
			require.NotContains(t, out.String(), "secret-")
		})
	}
}
