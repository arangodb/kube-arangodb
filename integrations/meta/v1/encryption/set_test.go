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
	"testing"

	"github.com/stretchr/testify/require"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util/crypto"
)

func Test_Set_Empty(t *testing.T) {
	encrypted, err := NewSet(newTestToken(t, "a")).Encrypt(t.Context(), []byte("secret"))
	require.NoError(t, err)

	s := NewSet()

	require.True(t, IsNoEncryptionError(s.Validate(t.Context())))

	_, err = s.Encrypt(t.Context(), []byte("secret"))
	require.True(t, IsNoEncryptionError(err))

	_, err = s.Decrypt(t.Context(), encrypted)
	require.True(t, IsNoEncryptionError(err))
}

func Test_Set_Validate(t *testing.T) {
	a, b := newTestToken(t, "a"), newTestToken(t, "b")
	k, server := newTestKMS(t, "key")

	require.NoError(t, NewSet(a, b, k).Validate(t.Context()))

	require.ErrorContains(t, NewSet(a, b, a).Validate(t.Context()), "is defined more than once")

	server.denied = "Encrypt"

	// All the problems are returned at once
	err := NewSet(a, a, k).Validate(t.Context())
	require.ErrorContains(t, err, "is defined more than once")
	require.ErrorContains(t, err, "not authorized")
}

func Test_Set_Encrypt(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")

	a, b, c := newTestToken(t, "a"), newTestToken(t, "b"), newTestToken(t, "c")
	k, server := newTestKMS(t, "key")

	encrypted, err := NewSet(a, b, k).Encrypt(t.Context(), secret)
	require.NoError(t, err)

	require.Len(t, encrypted.GetSets(), 3)
	require.Equal(t, a.ID(), encrypted.GetSets()[0].GetId())
	require.Equal(t, b.ID(), encrypted.GetSets()[1].GetId())
	require.Equal(t, k.ID(), encrypted.GetSets()[2].GetId())

	// The hash is saved in plain text, so it must not expose the AES key
	require.NotEqual(t, hex.EncodeToString(crypto.EncryptionKey(secret).Key()), encrypted.GetHash())

	for name, s := range map[string]Base{
		"All":                      NewSet(a, b, k),
		"First":                    NewSet(a),
		"Second":                   NewSet(b),
		"KMS":                      NewSet(k),
		"With not matching":        NewSet(c, b),
		"With different order":     NewSet(k, b, a),
		"With not matching at end": NewSet(a, c),
	} {
		t.Run(name, func(t *testing.T) {
			data, err := s.Decrypt(t.Context(), encrypted)
			require.NoError(t, err)
			require.Equal(t, secret, data)
		})
	}

	t.Run("Not matching", func(t *testing.T) {
		_, err := NewSet(c).Decrypt(t.Context(), encrypted)
		require.True(t, IsNoEncryptionError(err))
	})

	t.Run("Missing encryption", func(t *testing.T) {
		_, err := NewSet(a).Decrypt(t.Context(), nil)
		require.True(t, IsNoEncryptionError(err))
	})

	t.Run("Empty secret", func(t *testing.T) {
		_, err := NewSet(a).Encrypt(t.Context(), nil)
		require.EqualError(t, err, "Secret is empty")
	})

	t.Run("Invalid hash", func(t *testing.T) {
		_, err := NewSet(a).Decrypt(t.Context(), &pbMetaV1.EncryptedStoreObjectEncryption{
			Hash: "invalid",
			Sets: encrypted.GetSets(),
		})
		require.ErrorContains(t, err, "has an invalid hash")
	})

	t.Run("One of the encryptions fails", func(t *testing.T) {
		server.denied = "Encrypt"

		_, err := NewSet(a, k).Encrypt(t.Context(), secret)
		require.ErrorContains(t, err, "not authorized")
	})

	t.Run("Next set is used if the matching one fails", func(t *testing.T) {
		server.denied = "Decrypt"

		in := &pbMetaV1.EncryptedStoreObjectEncryption{
			Hash: encrypted.GetHash(),
			Sets: []*pbMetaV1.EncryptedStoreObjectEncryptionSet{encrypted.GetSets()[2], encrypted.GetSets()[0]},
		}

		data, err := NewSet(k, a).Decrypt(t.Context(), in)
		require.NoError(t, err)
		require.Equal(t, secret, data)

		_, err = NewSet(k).Decrypt(t.Context(), in)
		require.ErrorContains(t, err, "not authorized")
		require.False(t, IsNoEncryptionError(err))
	})
}
