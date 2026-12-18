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

package resources

import (
	"testing"

	"github.com/stretchr/testify/require"
	core "k8s.io/api/core/v1"

	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
)

func Test_storageS3EnvAuthEnabled(t *testing.T) {
	withEnvAuth := func(value string) *core.Secret {
		return &core.Secret{Data: map[string][]byte{utilConstants.SecretCredentialsS3EnvAuth: []byte(value)}}
	}

	t.Run("Nil secret is static auth", func(t *testing.T) {
		require.False(t, storageS3EnvAuthEnabled(nil))
	})

	t.Run("Absent AWS_ENV_AUTH key is static auth", func(t *testing.T) {
		require.False(t, storageS3EnvAuthEnabled(&core.Secret{Data: map[string][]byte{
			utilConstants.SecretCredentialsAccessKey: []byte("AKIA..."),
			utilConstants.SecretCredentialsSecretKey: []byte("secret"),
		}}))
	})

	t.Run("Truthy values enable env auth", func(t *testing.T) {
		for _, v := range []string{"true", "TRUE", "True", "1", "t", " true\n"} {
			require.Truef(t, storageS3EnvAuthEnabled(withEnvAuth(v)), "value %q should enable env auth", v)
		}
	})

	t.Run("Falsey values keep static auth", func(t *testing.T) {
		for _, v := range []string{"false", "0", "f", ""} {
			require.Falsef(t, storageS3EnvAuthEnabled(withEnvAuth(v)), "value %q should keep static auth", v)
		}
	})

	t.Run("Non-boolean value keeps static auth", func(t *testing.T) {
		require.False(t, storageS3EnvAuthEnabled(withEnvAuth("yes-please")))
	})
}
