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
	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
	"github.com/arangodb/kube-arangodb/pkg/util"
)

// Test_IntegrationLinkV1_ExternalAuth asserts the link sidecar authenticates its external listener with
// the cluster JWT when the deployment is authenticated, so a direct (non-gateway) caller cannot reach the
// link API unauthenticated; when the deployment is not authenticated there is no identity boundary and the
// listener is left open.
func Test_IntegrationLinkV1_ExternalAuth(t *testing.T) {
	t.Run("Authenticated requires a JWT on the external listener", func(t *testing.T) {
		i := NewIntegrationLinkV1(api.DeploymentSpec{})
		require.True(t, i.Spec.IsAuthenticated())

		envs, err := i.Envs()
		require.NoError(t, err)

		v, ok := envByName(envs, "SERVICES_EXTERNAL_AUTH_TYPE")
		require.True(t, ok, "external auth type must be set when authenticated")
		require.Equal(t, "jwt", v)

		s, ok := envByName(envs, "SERVICES_EXTERNAL_AUTH_SECRET")
		require.True(t, ok, "external auth secret must point at the mounted cluster JWT")
		require.Equal(t, shared.ClusterJWTSecretVolumeMountDir, s)
	})

	t.Run("Unauthenticated leaves the external listener open", func(t *testing.T) {
		i := NewIntegrationLinkV1(api.DeploymentSpec{
			Authentication: api.AuthenticationSpec{JWTSecretName: util.NewType(api.JWTSecretNameDisabled)},
		})
		require.False(t, i.Spec.IsAuthenticated())

		envs, err := i.Envs()
		require.NoError(t, err)

		_, ok := envByName(envs, "SERVICES_EXTERNAL_AUTH_TYPE")
		require.False(t, ok, "external auth must be absent when there is no identity boundary")
	})
}
