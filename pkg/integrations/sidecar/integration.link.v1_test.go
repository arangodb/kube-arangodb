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

package sidecar

import (
	"testing"

	"github.com/stretchr/testify/require"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	"github.com/arangodb/kube-arangodb/pkg/util"
)

// Test_IntegrationLinkV1_ExternalAuth asserts the link sidecar authenticates its external listener when the
// deployment is authenticated, so a direct (non-gateway) caller cannot reach the link API unauthenticated.
// Tokens are validated through the AuthenticationV1 service - not a mounted signing secret, which a Pod
// served by the central integration service does not have. When the deployment is not authenticated there
// is no identity boundary and the listener is left open.
func Test_IntegrationLinkV1_ExternalAuth(t *testing.T) {
	t.Run("Authenticated validates tokens through the authentication service", func(t *testing.T) {
		i := NewIntegrationLinkV1(api.DeploymentSpec{}, false)
		require.True(t, i.Spec.IsAuthenticated())

		envs, err := i.Envs()
		require.NoError(t, err)

		v, ok := envByName(envs, "SERVICES_EXTERNAL_AUTH_TYPE")
		require.True(t, ok, "external auth type must be set when authenticated")
		require.Equal(t, "integration", v)

		_, ok = envByName(envs, "SERVICES_EXTERNAL_AUTH_SECRET")
		require.False(t, ok, "the link sidecar must not depend on a mounted cluster JWT secret")

		_, _, err = i.Volumes()
		require.NoError(t, err)
	})

	t.Run("Unauthenticated leaves the external listener open", func(t *testing.T) {
		i := NewIntegrationLinkV1(api.DeploymentSpec{
			Authentication: api.AuthenticationSpec{JWTSecretName: util.NewType(api.JWTSecretNameDisabled)},
		}, true)
		require.False(t, i.Spec.IsAuthenticated())

		envs, err := i.Envs()
		require.NoError(t, err)

		_, ok := envByName(envs, "SERVICES_EXTERNAL_AUTH_TYPE")
		require.False(t, ok, "external auth must be absent when there is no identity boundary")

		_, ok = envByName(envs, "INTEGRATION_LINK_V1_RBAC")
		require.False(t, ok, "there is nothing to authorize without identities")
	})
}

// Test_IntegrationLinkV1_RBAC asserts the authorization check is switched on only where the AuthorizationV1
// service is available: an authenticated deployment served by the central integration service.
func Test_IntegrationLinkV1_RBAC(t *testing.T) {
	t.Run("Central", func(t *testing.T) {
		envs, err := NewIntegrationLinkV1(api.DeploymentSpec{}, true).Envs()
		require.NoError(t, err)

		v, ok := envByName(envs, "INTEGRATION_LINK_V1_RBAC")
		require.True(t, ok)
		require.Equal(t, "true", v)
	})

	t.Run("Not central", func(t *testing.T) {
		envs, err := NewIntegrationLinkV1(api.DeploymentSpec{}, false).Envs()
		require.NoError(t, err)

		_, ok := envByName(envs, "INTEGRATION_LINK_V1_RBAC")
		require.False(t, ok)
	})
}
