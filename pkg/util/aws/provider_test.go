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

package aws

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func Test_Provider_Default(t *testing.T) {
	// ProviderTypeDefault supplies no explicit credentials provider; the session resolves credentials
	// through the SDK default chain (Pod Identity / IRSA / env / instance role).
	prov, err := Provider{Type: ProviderTypeDefault}.Provider()
	require.NoError(t, err)
	require.Nil(t, prov)
}

func Test_Provider_Static(t *testing.T) {
	prov, err := Provider{
		Type:   ProviderTypeStatic,
		Static: ProviderConfigStatic{AccessKeyID: "a", SecretAccessKey: "b"},
	}.Provider()
	require.NoError(t, err)
	require.NotNil(t, prov)
}

func Test_Provider_Unknown(t *testing.T) {
	_, err := Provider{Type: ProviderType("nope")}.Provider()
	require.Error(t, err)
}

func Test_Config_GetAWSSession(t *testing.T) {
	t.Run("Default chain builds a session without explicit credentials", func(t *testing.T) {
		s, err := Config{
			Endpoint: "https://s3.example.com",
			Region:   "eu-central-1",
			Provider: Provider{Type: ProviderTypeDefault},
		}.GetAWSSession()
		require.NoError(t, err)
		require.NotNil(t, s)
	})

	t.Run("Static credentials build a session", func(t *testing.T) {
		s, err := Config{
			Endpoint: "https://s3.example.com",
			Provider: Provider{
				Type:   ProviderTypeStatic,
				Static: ProviderConfigStatic{AccessKeyID: "a", SecretAccessKey: "b"},
			},
		}.GetAWSSession()
		require.NoError(t, err)
		require.NotNil(t, s)
	})

	t.Run("Unknown provider fails", func(t *testing.T) {
		_, err := Config{
			Provider: Provider{Type: ProviderType("nope")},
		}.GetAWSSession()
		require.Error(t, err)
	})
}
