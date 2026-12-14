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

package token

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Test_PathRestrictedToken asserts a token limited to specific request paths (allowed_paths) is never
// resolved to an identity. Such a token carries no username, so accepting it would make its holder - e.g.
// whoever can read the metrics exporter token or the probe tokens in a Pod spec - a superuser.
func Test_PathRestrictedToken(t *testing.T) {
	secret := NewSecret([]byte("unit-test-cluster-jwt-secret"))

	sign := func(mods ...func(Claims) Claims) string {
		c := NewClaims().With(WithDefaultClaims())
		for _, m := range mods {
			c = m(c)
		}
		token, err := secret.Sign(c)
		require.NoError(t, err)
		return token
	}

	t.Run("a path-restricted token is rejected", func(t *testing.T) {
		_, _, _, err := secret.Details(sign(WithServerID("exporter"), WithAllowedPaths("/_admin/statistics")))
		require.ErrorIs(t, err, ErrPathRestrictedToken)
	})

	t.Run("a server token without a path restriction is accepted as a superuser", func(t *testing.T) {
		user, _, _, err := secret.Details(sign(WithServerID("kube-arangodb")))
		require.NoError(t, err)
		require.Nil(t, user)
	})

	t.Run("a named user token is accepted", func(t *testing.T) {
		user, _, _, err := secret.Details(sign(WithUsername("alice")))
		require.NoError(t, err)
		require.NotNil(t, user)
		require.Equal(t, "alice", *user)
	})

	t.Run("claims", func(t *testing.T) {
		require.False(t, IsPathRestricted(Claims{}))
		require.False(t, IsPathRestricted(Claims{ClaimAllowedPaths: nil}))
		require.False(t, IsPathRestricted(Claims{ClaimAllowedPaths: []string{}}))
		require.False(t, IsPathRestricted(Claims{ClaimAllowedPaths: []interface{}{}}))
		require.True(t, IsPathRestricted(Claims{ClaimAllowedPaths: []string{"/_api/version"}}))
		require.True(t, IsPathRestricted(Claims{ClaimAllowedPaths: []interface{}{"/_api/version"}}))
		// A claim of an unexpected type fails closed.
		require.True(t, IsPathRestricted(Claims{ClaimAllowedPaths: "/_api/version"}))
	})
}
