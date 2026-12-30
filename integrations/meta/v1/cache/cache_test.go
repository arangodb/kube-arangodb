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

package cache

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/wrapperspb"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	"github.com/arangodb/kube-arangodb/integrations/meta/v1/encryption"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	tcache "github.com/arangodb/kube-arangodb/pkg/util/tests/cache"
)

func newTestObject(t *testing.T, key, value string) *Object {
	object, err := anypb.New(wrapperspb.String(value))
	require.NoError(t, err)

	return &Object{
		Key:    key,
		Rev:    util.NewType("rev"),
		Meta:   &ObjectMeta{Updated: meta.NewTime(time.Unix(1000, 0))},
		Object: ObjectProto{Object: object},
	}
}

func newTestToken(t *testing.T, token string) encryption.Encryption {
	e, err := encryption.NewToken(token)
	require.NoError(t, err)

	return e
}

func requireValue(t *testing.T, c cache.RemoteCache[*Object], key, value string) {
	obj, exists, err := c.Get(t.Context(), key)
	require.NoError(t, err)
	require.True(t, exists)
	require.Equal(t, key, obj.Key)

	var v wrapperspb.StringValue
	require.NoError(t, obj.Object.Object.UnmarshalTo(&v))
	require.Equal(t, value, v.GetValue())
}

func Test_EncryptedRemoteCache(t *testing.T) {
	a, b, c := newTestToken(t, "a"), newTestToken(t, "b"), newTestToken(t, "c")

	store := tcache.NewRemoteCache[*Object]()

	e := NewEncryptedRemoteCache(store, encryption.NewSet(a, b))
	require.NoError(t, e.Init(t.Context()))

	obj := newTestObject(t, "key", "very-secret-value")
	original := proto.Clone(obj.Object.Object)

	require.NoError(t, e.Put(t.Context(), "key", obj))
	require.True(t, proto.Equal(original, obj.Object.Object), "Object of the caller must not be changed")

	requireValue(t, e, "key", "very-secret-value")

	stored, exists, err := store.Get(t.Context(), "key")
	require.NoError(t, err)
	require.True(t, exists)
	require.True(t, stored.Object.Object.MessageIs(&pbMetaV1.EncryptedStoreObject{}))
	require.NotContains(t, string(stored.Object.Object.GetValue()), "very-secret-value")
	require.NotContains(t, string(stored.Object.Object.GetValue()), "StringValue")

	// The metadata of the object is saved as it is
	require.Equal(t, "rev", stored.GetRev())
	require.Equal(t, int64(1000), stored.Meta.Updated.Unix())

	t.Run("Each object has its own secret", func(t *testing.T) {
		require.NoError(t, e.Put(t.Context(), "same", newTestObject(t, "same", "very-secret-value")))

		same, _, err := store.Get(t.Context(), "same")
		require.NoError(t, err)

		var x, y pbMetaV1.EncryptedStoreObject
		require.NoError(t, stored.Object.Object.UnmarshalTo(&x))
		require.NoError(t, same.Object.Object.UnmarshalTo(&y))
		require.NotEqual(t, x.GetEncryption().GetHash(), y.GetEncryption().GetHash())
		require.NotEqual(t, x.GetObject(), y.GetObject())
	})

	t.Run("Any of the encryptions", func(t *testing.T) {
		requireValue(t, NewEncryptedRemoteCache(store, encryption.NewSet(a)), "key", "very-secret-value")
		requireValue(t, NewEncryptedRemoteCache(store, encryption.NewSet(c, b)), "key", "very-secret-value")
	})

	t.Run("Not matching encryption", func(t *testing.T) {
		for _, base := range []encryption.Base{encryption.NewSet(c), encryption.NewUnencrypted()} {
			_, exists, err := NewEncryptedRemoteCache(store, base).Get(t.Context(), "key")
			require.True(t, encryption.IsNoEncryptionError(err))
			require.False(t, exists)
		}
	})

	t.Run("Changed object", func(t *testing.T) {
		var changed pbMetaV1.EncryptedStoreObject
		require.NoError(t, stored.Object.Object.UnmarshalTo(&changed))
		changed.Object[len(changed.Object)-1] ^= 1

		object, err := anypb.New(&changed)
		require.NoError(t, err)
		require.NoError(t, store.Put(t.Context(), "changed", &Object{Key: "changed", Object: ObjectProto{Object: object}}))

		_, _, err = e.Get(t.Context(), "changed")
		require.Error(t, err)
		require.False(t, encryption.IsNoEncryptionError(err))
	})

	t.Run("Move, List and Remove", func(t *testing.T) {
		require.NoError(t, e.Put(t.Context(), "from", newTestObject(t, "from", "moved")))

		result, err := e.Move(t.Context(), "from", "to", "")
		require.NoError(t, err)
		require.Equal(t, cache.MoveResultMoved, result)
		requireValue(t, e, "to", "moved")

		keys, err := e.List(t.Context(), 10, "to")
		require.NoError(t, err)
		defer keys.Close()

		batch, err := keys.Next(t.Context())
		require.NoError(t, err)
		require.Equal(t, []string{"to"}, batch)

		removed, err := e.Remove(t.Context(), "to")
		require.NoError(t, err)
		require.True(t, removed)

		_, exists, err := e.Get(t.Context(), "to")
		require.NoError(t, err)
		require.False(t, exists)
	})
}

func Test_EncryptedRemoteCache_Unencrypted(t *testing.T) {
	store := tcache.NewRemoteCache[*Object]()

	u := NewEncryptedRemoteCache(store, encryption.NewUnencrypted())

	require.NoError(t, u.Put(t.Context(), "key", newTestObject(t, "key", "value")))
	requireValue(t, u, "key", "value")

	// The object is saved in the same way as without the encryption
	requireValue(t, store, "key", "value")

	// The object saved before the encryption was enabled can still be read
	requireValue(t, NewEncryptedRemoteCache(store, encryption.NewSet(newTestToken(t, "a"))), "key", "value")
}

func Test_EncryptedRemoteCache_Object(t *testing.T) {
	encrypted, err := anypb.New(&pbMetaV1.EncryptedStoreObject{})
	require.NoError(t, err)

	for name, base := range map[string]encryption.Base{
		"Encrypted":   encryption.NewSet(newTestToken(t, "a")),
		"Unencrypted": encryption.NewUnencrypted(),
	} {
		t.Run(name, func(t *testing.T) {
			store := tcache.NewRemoteCache[*Object]()
			c := NewEncryptedRemoteCache(store, base)

			require.ErrorContains(t, c.Put(t.Context(), "key", &Object{Key: "key", Object: ObjectProto{Object: encrypted}}), "is not allowed")

			_, exists, err := store.Get(t.Context(), "key")
			require.NoError(t, err)
			require.False(t, exists)

			require.NoError(t, c.Put(t.Context(), "nil", &Object{Key: "nil"}))

			obj, exists, err := c.Get(t.Context(), "nil")
			require.NoError(t, err)
			require.True(t, exists)
			require.Nil(t, obj.Object.Object)
		})
	}
}

func Test_EncryptedRemoteCache_SetEncryption(t *testing.T) {
	a, b := newTestToken(t, "a"), newTestToken(t, "b")

	c := NewEncryptedRemoteCache(tcache.NewRemoteCache[*Object](), encryption.NewUnencrypted())
	require.NoError(t, c.Put(t.Context(), "unencrypted", newTestObject(t, "unencrypted", "value")))

	c.SetEncryption(encryption.NewSet(a))
	require.NoError(t, c.Put(t.Context(), "key", newTestObject(t, "key", "value")))
	requireValue(t, c, "unencrypted", "value")
	requireValue(t, c, "key", "value")

	// Rotation: both encryptions are used until the object is saved again
	c.SetEncryption(encryption.NewSet(b, a))
	requireValue(t, c, "key", "value")

	c.SetEncryption(encryption.NewSet(b))
	_, _, err := c.Get(t.Context(), "key")
	require.True(t, encryption.IsNoEncryptionError(err))

	c.SetEncryption(encryption.NewSet(b, a))
	obj, _, err := c.Get(t.Context(), "key")
	require.NoError(t, err)
	require.NoError(t, c.Put(t.Context(), "key", obj))

	c.SetEncryption(encryption.NewSet(b))
	requireValue(t, c, "key", "value")

	t.Run("Concurrent", func(t *testing.T) {
		var wg sync.WaitGroup
		defer wg.Wait()

		for range 8 {
			wg.Go(func() {
				for range 100 {
					c.SetEncryption(encryption.NewSet(a, b))
				}
			})
			wg.Go(func() {
				for range 100 {
					if _, _, err := c.Get(t.Context(), "key"); err != nil {
						t.Errorf("Unable to get object: %v", err)
					}
				}
			})
		}
	})
}
