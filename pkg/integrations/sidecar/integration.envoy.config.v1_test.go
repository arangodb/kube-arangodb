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
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	core "k8s.io/api/core/v1"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
	"github.com/arangodb/kube-arangodb/pkg/util"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
)

// Test_IntegrationEnvoyConfigV1_TLS asserts the gateway control channel - on which the operator sends its
// superuser token - is served over TLS with the member's keyfile when the deployment is secured, and plain
// otherwise.
func Test_IntegrationEnvoyConfigV1_TLS(t *testing.T) {
	keyfile := filepath.Join(shared.TLSKeyfileVolumeMountDir, utilConstants.SecretTLSKeyfile)

	hasKeyfileMount := func(mounts []core.VolumeMount) bool {
		for _, m := range mounts {
			if m.Name == shared.TlsKeyfileVolumeName && m.MountPath == shared.TLSKeyfileVolumeMountDir && m.ReadOnly {
				return true
			}
		}
		return false
	}

	t.Run("Secured", func(t *testing.T) {
		i := IntegrationEnvoyConfigV1{Spec: api.DeploymentSpec{}}
		require.True(t, i.Spec.TLS.IsSecure())

		envs, err := i.Envs()
		require.NoError(t, err)

		v, ok := envByName(envs, "SERVICES_EXTERNAL_TLS_KEYFILE")
		require.True(t, ok, "the control channel must be served over TLS on a secured deployment")
		require.Equal(t, keyfile, v)

		_, mounts, err := i.Volumes()
		require.NoError(t, err)
		require.True(t, hasKeyfileMount(mounts), "the keyfile must be mounted into the sidecar")
	})

	t.Run("Not secured", func(t *testing.T) {
		i := IntegrationEnvoyConfigV1{Spec: api.DeploymentSpec{
			TLS: api.TLSSpec{CASecretName: util.NewType(api.CASecretNameDisabled)},
		}}
		require.False(t, i.Spec.TLS.IsSecure())

		envs, err := i.Envs()
		require.NoError(t, err)

		_, ok := envByName(envs, "SERVICES_EXTERNAL_TLS_KEYFILE")
		require.False(t, ok)

		_, mounts, err := i.Volumes()
		require.NoError(t, err)
		require.False(t, hasKeyfileMount(mounts))
	})
}

// Test_IntegrationEnvoyConfigV1_Auth asserts the gateway control channel validates caller tokens with the
// cluster JWT secret when the deployment is authenticated, so its superuser gate is enforced on the network
// listener, and is left open only when the deployment itself has no authentication.
func Test_IntegrationEnvoyConfigV1_Auth(t *testing.T) {
	t.Run("Authenticated", func(t *testing.T) {
		i := IntegrationEnvoyConfigV1{Spec: api.DeploymentSpec{}}
		require.True(t, i.Spec.IsAuthenticated())

		envs, err := i.Envs()
		require.NoError(t, err)

		v, ok := envByName(envs, "SERVICES_EXTERNAL_AUTH_TYPE")
		require.True(t, ok, "the control channel must authenticate its callers on an authenticated deployment")
		require.Equal(t, "jwt", v)

		v, ok = envByName(envs, "SERVICES_EXTERNAL_AUTH_SECRET")
		require.True(t, ok)
		require.Equal(t, shared.ClusterJWTSecretVolumeMountDir, v)
	})

	t.Run("Not authenticated", func(t *testing.T) {
		i := IntegrationEnvoyConfigV1{Spec: api.DeploymentSpec{
			Authentication: api.AuthenticationSpec{JWTSecretName: util.NewType(api.JWTSecretNameDisabled)},
		}}
		require.False(t, i.Spec.IsAuthenticated())

		envs, err := i.Envs()
		require.NoError(t, err)

		_, ok := envByName(envs, "SERVICES_EXTERNAL_AUTH_TYPE")
		require.False(t, ok)

		_, ok = envByName(envs, "SERVICES_EXTERNAL_AUTH_SECRET")
		require.False(t, ok)
	})
}
