//
// DISCLAIMER
//
// Copyright 2024-2025 ArangoDB GmbH, Cologne, Germany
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
	core "k8s.io/api/core/v1"
)

func Test_IntegrationMetaV1_Keys(t *testing.T) {
	keys := func(i IntegrationMetaV1) []core.EnvVar {
		envs, err := i.Envs()
		require.NoError(t, err)

		var r []core.EnvVar
		for _, e := range envs {
			if e.Name == "INTEGRATION_META_V1_KEYS" {
				r = append(r, e)
			}
		}
		return r
	}

	t.Run("Without a Secret nothing changes", func(t *testing.T) {
		i := IntegrationMetaV1{}
		volumes, mounts, err := i.Volumes()
		require.NoError(t, err)
		require.Empty(t, volumes)
		require.Empty(t, mounts)
		require.Empty(t, keys(i))
	})

	t.Run("The whole Secret is mounted and not optional", func(t *testing.T) {
		i := IntegrationMetaV1{KeysSecret: MetaKeysSecretName("db")}
		volumes, mounts, err := i.Volumes()
		require.NoError(t, err)
		require.Equal(t, []core.Volume{{Name: "meta-encryption", VolumeSource: core.VolumeSource{Secret: &core.SecretVolumeSource{SecretName: "db-meta-encryption"}}}}, volumes)
		require.Equal(t, []core.VolumeMount{{Name: "meta-encryption", MountPath: "/secrets/meta-encryption", ReadOnly: true}}, mounts)
		require.Equal(t, []core.EnvVar{{Name: "INTEGRATION_META_V1_KEYS", Value: "/secrets/meta-encryption"}}, keys(i))
	})
}
