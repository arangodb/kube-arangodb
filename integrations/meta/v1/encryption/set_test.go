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
	"context"
	"encoding/hex"
	"fmt"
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

// Test_Set_Order checks that the Encryptions decrypt in their order, and not in the order the object was saved with
func Test_Set_Order(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")

	a := newTestToken(t, "a")
	k, server := newTestKMS(t, "key")

	encrypted, err := NewSet(k, a).Encrypt(t.Context(), secret)
	require.NoError(t, err)
	require.Equal(t, k.ID(), encrypted.GetSets()[0].GetId())

	// The token is the first one now, so the KMS is not called
	server.keys = nil

	data, err := NewSet(a, k).Decrypt(t.Context(), encrypted)
	require.NoError(t, err)
	require.Equal(t, secret, data)
	require.Empty(t, server.keys)

	data, err = NewSet(k, a).Decrypt(t.Context(), encrypted)
	require.NoError(t, err)
	require.Equal(t, secret, data)
	require.Len(t, server.keys["Decrypt"], 1)

	t.Run("The call which ended does not use the next set", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()

		_, err := NewSet(a).Decrypt(ctx, encrypted)
		require.ErrorIs(t, err, context.Canceled)
	})

	t.Run("The next set is used if the secret of a set has another hash", func(t *testing.T) {
		b := newTestToken(t, "b")

		other, err := a.Encrypt(t.Context(), []byte("another secret"))
		require.NoError(t, err)

		set, err := b.Encrypt(t.Context(), secret)
		require.NoError(t, err)

		data, err := NewSet(a, b).Decrypt(t.Context(), &pbMetaV1.EncryptedStoreObjectEncryption{
			Hash: encrypted.GetHash(),
			Sets: []*pbMetaV1.EncryptedStoreObjectEncryptionSet{other, set},
		})
		require.NoError(t, err)
		require.Equal(t, secret, data)
	})
}

// Test_Set_Limits checks the Sets which can not be used
func Test_Set_Limits(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")

	a := newTestToken(t, "a")

	encrypted, err := NewSet(a).Encrypt(t.Context(), secret)
	require.NoError(t, err)

	t.Run("Too many encryptions", func(t *testing.T) {
		encryptions := make([]Encryption, maxSets+1)
		for id := range encryptions {
			encryptions[id] = newTestToken(t, fmt.Sprintf("token-%d", id))
		}

		require.NoError(t, NewSet(encryptions[:maxSets]...).Validate(t.Context()))
		require.ErrorContains(t, NewSet(encryptions...).Validate(t.Context()), "at most 16 are allowed")

		_, err := NewSet(encryptions...).Encrypt(t.Context(), secret)
		require.ErrorContains(t, err, "at most 16 are allowed")
	})

	t.Run("Too many sets of the object", func(t *testing.T) {
		in := &pbMetaV1.EncryptedStoreObjectEncryption{Hash: encrypted.GetHash()}
		for range maxSets + 1 {
			in.Sets = append(in.Sets, encrypted.GetSets()[0])
		}

		_, err := NewSet(a).Decrypt(t.Context(), in)
		require.ErrorContains(t, err, "at most 16 are allowed")

		in.Sets = in.Sets[:maxSets]

		data, err := NewSet(a).Decrypt(t.Context(), in)
		require.NoError(t, err)
		require.Equal(t, secret, data)
	})

	t.Run("Encryption which is not set", func(t *testing.T) {
		s := NewSet(nil)

		require.ErrorContains(t, s.Validate(t.Context()), "Encryption 0 is not set")

		_, err := s.Encrypt(t.Context(), secret)
		require.ErrorContains(t, err, "Encryption 0 is not set")

		_, err = s.Decrypt(t.Context(), encrypted)
		require.True(t, IsNoEncryptionError(err))

		// The other encryptions still decrypt
		data, err := NewSet(nil, a).Decrypt(t.Context(), encrypted)
		require.NoError(t, err)
		require.Equal(t, secret, data)
	})

	t.Run("The list of the encryptions is copied", func(t *testing.T) {
		list := []Encryption{a}

		s := NewSet(list...)
		list[0] = newTestToken(t, "b")

		data, err := s.Decrypt(t.Context(), encrypted)
		require.NoError(t, err)
		require.Equal(t, secret, data)
	})
}

// Test_Set_DecryptOnly checks the encryption of a key which is retired: its objects are read, but new ones do not get it
func Test_Set_DecryptOnly(t *testing.T) {
	secret := []byte("0123456789abcdef0123456789abcdef")

	a, b := newTestToken(t, "a"), newTestToken(t, "b")

	old, err := NewSet(a).Encrypt(t.Context(), secret)
	require.NoError(t, err)

	s := NewSet(NewDecryptOnly(a), b)
	require.NoError(t, s.Validate(t.Context()))

	data, err := s.Decrypt(t.Context(), old)
	require.NoError(t, err)
	require.Equal(t, secret, data)

	encrypted, err := s.Encrypt(t.Context(), secret)
	require.NoError(t, err)
	require.Len(t, encrypted.GetSets(), 1)
	require.Equal(t, b.ID(), encrypted.GetSets()[0].GetId())

	// The retired key does not read the new objects
	_, err = NewSet(a).Decrypt(t.Context(), encrypted)
	require.True(t, IsNoEncryptionError(err))

	t.Run("Only", func(t *testing.T) {
		only := NewSet(NewDecryptOnly(a))

		require.ErrorContains(t, only.Validate(t.Context()), "at least one has to encrypt")

		_, err := only.Encrypt(t.Context(), secret)
		require.True(t, IsNoEncryptionError(err))

		_, err = NewDecryptOnly(a).Encrypt(t.Context(), secret)
		require.True(t, IsDecryptOnlyError(err))
	})

	t.Run("The key which is not allowed to encrypt anymore is valid", func(t *testing.T) {
		k, server := newTestKMS(t, "key")
		server.denied = "Encrypt"

		require.Error(t, NewSet(k).Validate(t.Context()))
		require.NoError(t, NewSet(NewDecryptOnly(k), b).Validate(t.Context()))
	})
}
