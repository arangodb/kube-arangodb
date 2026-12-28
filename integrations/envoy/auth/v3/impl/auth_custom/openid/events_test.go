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
	goHttp "net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	pbEnvoyAuthV3 "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	platformAuthenticationApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1/authentication"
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
