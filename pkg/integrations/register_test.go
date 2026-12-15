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

package integrations

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Test_ServiceConfiguration_AuthType asserts a listener is never silently left without authentication: an
// unknown auth type is an error, and the "jwt" type needs the path of the secret it validates tokens with.
func Test_ServiceConfiguration_AuthType(t *testing.T) {
	t.Run("none leaves the listener without an authenticator", func(t *testing.T) {
		var s serviceConfiguration
		s.auth.t = "None"

		cfg, err := s.Config()
		require.NoError(t, err)
		require.Nil(t, cfg.Authenticator)
	})

	t.Run("an empty type is treated as none", func(t *testing.T) {
		var s serviceConfiguration

		cfg, err := s.Config()
		require.NoError(t, err)
		require.Nil(t, cfg.Authenticator)
	})

	t.Run("an unknown type is rejected", func(t *testing.T) {
		var s serviceConfiguration
		s.auth.t = "jwtt"

		_, err := s.Config()
		require.Error(t, err)
	})

	t.Run("jwt requires a secret path", func(t *testing.T) {
		var s serviceConfiguration
		s.auth.t = "JWT"

		_, err := s.Config()
		require.Error(t, err)
	})

	t.Run("jwt with a secret path installs an authenticator", func(t *testing.T) {
		var s serviceConfiguration
		s.auth.t = "jwt"
		s.auth.secret = t.TempDir()

		cfg, err := s.Config()
		require.NoError(t, err)
		require.NotNil(t, cfg.Authenticator)
	})
}
