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

package encryption

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func Test_Unencrypted(t *testing.T) {
	encrypted, err := NewSet(newTestToken(t, "a")).Encrypt(t.Context(), []byte("secret"))
	require.NoError(t, err)

	u := NewUnencrypted()

	require.NoError(t, u.Validate(t.Context()))

	// Only this Base tells that the objects are saved as they are
	require.True(t, IsUnencrypted(u))
	require.False(t, IsUnencrypted(NewSet()))
	require.False(t, IsUnencrypted(NewSet(newTestToken(t, "a"))))
	require.False(t, IsUnencrypted(nil))

	_, err = u.Encrypt(t.Context(), []byte("secret"))
	require.True(t, IsNoEncryptionError(err))

	_, err = u.Decrypt(t.Context(), encrypted)
	require.True(t, IsNoEncryptionError(err))
}
