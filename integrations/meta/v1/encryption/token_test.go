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
	"encoding/hex"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util/crypto"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

func newTestToken(t *testing.T, token string) Encryption {
	e, err := NewToken(token)
	require.NoError(t, err)

	return e
}

func Test_Token_Validate(t *testing.T) {
	_, err := NewToken("")
	require.EqualError(t, err, "Token is empty")

	require.EqualError(t, tokenEncryption{}.Validate(t.Context()), "Token is empty")

	require.NoError(t, newTestToken(t, "a").Validate(t.Context()))
}

func Test_Token_ID(t *testing.T) {
	// The ID is saved with the objects, so it must never change
	require.Equal(t, "bf5d3affb73efd2ec6c36ad3112dd933efed63c4e1cbffcfa88e2759c144f2d8", newTestToken(t, "a").ID())

	require.Equal(t, newTestToken(t, "a").ID(), newTestToken(t, "a").ID())
	require.NotEqual(t, newTestToken(t, "a").ID(), newTestToken(t, "b").ID())

	// The ID is saved in plain text, so it must not expose the AES key
	require.NotEqual(t, hex.EncodeToString(crypto.EncryptionKey("a").Key()), newTestToken(t, "a").ID())
}

func Test_Token_Encrypt(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")

	e := newTestToken(t, "a")

	set, err := e.Encrypt(t.Context(), secret)
	require.NoError(t, err)

	require.Equal(t, e.ID(), set.GetId())
	require.Equal(t, pbMetaV1.EncryptedStoreObjectEncryptionType_token, set.GetType())
	require.NotContains(t, string(set.GetSecret()), string(secret))

	t.Run("Same token", func(t *testing.T) {
		data, err := newTestToken(t, "a").Decrypt(t.Context(), set)
		require.NoError(t, err)
		require.Equal(t, secret, data)
	})

	t.Run("Different token", func(t *testing.T) {
		_, err := newTestToken(t, "b").Decrypt(t.Context(), set)
		require.True(t, IsSetMismatchError(err))
	})

	t.Run("Missing set", func(t *testing.T) {
		_, err := e.Decrypt(t.Context(), nil)
		require.True(t, IsSetMismatchError(err))
	})

	t.Run("Unspecified type", func(t *testing.T) {
		_, err := e.Decrypt(t.Context(), &pbMetaV1.EncryptedStoreObjectEncryptionSet{
			Id:     set.GetId(),
			Secret: set.GetSecret(),
		})
		require.True(t, IsSetMismatchError(err))
	})

	t.Run("Changed secret", func(t *testing.T) {
		changed := append([]byte{}, set.GetSecret()...)
		changed[len(changed)-1] ^= 1

		_, err := e.Decrypt(t.Context(), &pbMetaV1.EncryptedStoreObjectEncryptionSet{
			Id:     set.GetId(),
			Type:   set.GetType(),
			Secret: changed,
		})
		require.Error(t, err)
		require.False(t, IsSetMismatchError(err))
	})
}

// Test_Token_Format checks that the token is not printed with the encryption, e.g. in a log or in an error
func Test_Token_Format(t *testing.T) {
	const token = "super-secret-token"

	e := newTestToken(t, token)

	for name, value := range map[string]any{
		"Encryption":   e,
		"Set":          NewSet(e),
		"Decrypt only": NewDecryptOnly(e),
		"Pointer":      &e,
		"Struct":       struct{ Encryption Encryption }{Encryption: e},
		"Error":        errors.Errorf("Unable to use %v", e),
	} {
		t.Run(name, func(t *testing.T) {
			for _, format := range []string{"%v", "%+v", "%#v", "%s", "%q"} {
				require.NotContains(t, fmt.Sprintf(format, value), token, format)
			}
		})
	}

	require.Equal(t, "token:"+e.ID(), fmt.Sprintf("%v", e))
}
