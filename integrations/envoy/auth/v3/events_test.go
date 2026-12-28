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

package v3

import (
	"context"
	goHttp "net/http"
	"testing"

	pbEnvoyAuthV3 "github.com/envoyproxy/go-control-plane/envoy/service/auth/v3"
	"github.com/stretchr/testify/require"

	pbImplEnvoyAuthV3Shared "github.com/arangodb/kube-arangodb/integrations/envoy/auth/v3/shared"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
)

type handlerFunc func(current *pbImplEnvoyAuthV3Shared.Response) error

func (h handlerFunc) Handle(_ context.Context, _ *pbEnvoyAuthV3.CheckRequest, current *pbImplEnvoyAuthV3Shared.Response) error {
	return h(current)
}

func Test_Events(t *testing.T) {
	request := &pbEnvoyAuthV3.CheckRequest{
		Attributes: &pbEnvoyAuthV3.AttributeContext{
			Request: &pbEnvoyAuthV3.AttributeContext_Request{
				Http: &pbEnvoyAuthV3.AttributeContext_HttpRequest{
					Method: goHttp.MethodGet,
					Host:   "example.com",
					Path:   "/callback?code=secret-code",
				},
			},
		},
	}

	for name, tc := range map[string]struct {
		handler handlerFunc
		event   string
	}{
		"Authenticated": {
			handler: func(current *pbImplEnvoyAuthV3Shared.Response) error {
				current.User = &pbImplEnvoyAuthV3Shared.ResponseAuth{User: "alice"}
				return nil
			},
			event: "authentication: Gateway request authenticated",
		},
		"No identity": {
			handler: func(*pbImplEnvoyAuthV3Shared.Response) error { return nil },
			event:   "authentication: Gateway request without an identity",
		},
		"Denied": {
			handler: func(*pbImplEnvoyAuthV3Shared.Response) error {
				return pbImplEnvoyAuthV3Shared.DeniedResponse{Code: goHttp.StatusForbidden}
			},
			event: "violations: Gateway request denied",
		},
		"Redirected": {
			handler: func(*pbImplEnvoyAuthV3Shared.Response) error {
				return pbImplEnvoyAuthV3Shared.NewCustomStaticResponse(&pbEnvoyAuthV3.CheckResponse{})
			},
			event: "authentication: Gateway request redirected by the login",
		},
		"Failed": {
			handler: func(*pbImplEnvoyAuthV3Shared.Response) error { return errors.Errorf("Broken") },
			event:   "system-errors: Gateway request check failed",
		},
		"Failed with the path": {
			handler: func(*pbImplEnvoyAuthV3Shared.Response) error {
				return errors.Errorf(`parse "/callback?code=secret-code%%zz": invalid URL escape "%%zz"`)
			},
			event: "system-errors: Gateway request check failed",
		},
	} {
		t.Run(name, func(t *testing.T) {
			out := fipsLogger.Capture(t, true)

			_, _ = (&impl{handler: tc.handler}).Check(t.Context(), request)

			require.Equal(t, []string{tc.event}, out.Events(t))
			require.NotContains(t, out.String(), "secret-code")

			for _, record := range out.Records(t) {
				require.Equal(t, "/callback", record["path"])
			}
		})
	}
}
