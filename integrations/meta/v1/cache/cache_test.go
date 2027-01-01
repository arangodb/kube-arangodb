//
// DISCLAIMER
//
// Copyright 2026-2027 ArangoDB GmbH, Cologne, Germany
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
	"context"
	"encoding/json"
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
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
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

// testBase is the Base which fails with the given errors, and keeps the secrets it encrypted
type testBase struct {
	encryption.Base

	encryptErr, decryptErr error

	secrets *[][]byte
}

func (b testBase) Encrypt(ctx context.Context, secret []byte) (*pbMetaV1.EncryptedStoreObjectEncryption, error) {
	if b.secrets != nil {
		*b.secrets = append(*b.secrets, secret)
	}

	if b.encryptErr != nil {
		return nil, b.encryptErr
	}

	return b.Base.Encrypt(ctx, secret)
}

func (b testBase) Decrypt(ctx context.Context, in *pbMetaV1.EncryptedStoreObjectEncryption) ([]byte, error) {
	if b.decryptErr != nil {
		return nil, b.decryptErr
	}

	return b.Base.Decrypt(ctx, in)
}

// sharedCache is the cache which returns the same object to each call, as the cache does which keeps the objects in memory
type sharedCache struct {
	cache.RemoteCache[*Object]

	objects map[string]*Object
}

func (s sharedCache) Get(ctx context.Context, key string) (*Object, bool, error) {
	if obj, ok := s.objects[key]; ok {
		return obj, true, nil
	}

	obj, exists, err := s.RemoteCache.Get(ctx, key)
	if err == nil && exists {
		s.objects[key] = obj
	}

	return obj, exists, err
}

// requireSets checks which encryptions the stored object is encrypted with
func requireSets(t *testing.T, store cache.RemoteCache[*Object], key string, encryptions ...encryption.Encryption) *pbMetaV1.EncryptedStoreObject {
	stored, exists, err := store.Get(t.Context(), key)
	require.NoError(t, err)
	require.True(t, exists)

	var object pbMetaV1.EncryptedStoreObject
	require.NoError(t, stored.Object.Object.UnmarshalTo(&object))

	ids := make([]string, 0, len(encryptions))
	for _, e := range encryptions {
		ids = append(ids, e.ID())
	}

	current := make([]string, 0, len(encryptions))
	for _, set := range object.GetEncryption().GetSets() {
		current = append(current, set.GetId())
	}

	require.Equal(t, ids, current)

	return &object
}

// Test_EncryptedRemoteCache_FailClosed checks that an object is saved as it is only if the encryption is disabled
func Test_EncryptedRemoteCache_FailClosed(t *testing.T) {
	a := newTestToken(t, "a")

	var secrets [][]byte

	for name, base := range map[string]encryption.Base{
		"Encryption fails":               testBase{Base: encryption.NewSet(a), encryptErr: errors.Errorf("KMS is not available")},
		"Encryption without a key":       encryption.NewSet(),
		"Encryption which only decrypts": encryption.NewSet(encryption.NewDecryptOnly(a)),
		"Encryption is not set":          nil,
	} {
		t.Run(name, func(t *testing.T) {
			store := tcache.NewRemoteCache[*Object]()
			c := NewEncryptedRemoteCache(store, base)

			err := c.Put(t.Context(), "key", newTestObject(t, "key", "value"))
			require.Error(t, err)
			require.True(t, IsEncryptionError(err))

			_, exists, err := store.Get(t.Context(), "key")
			require.NoError(t, err)
			require.False(t, exists)

			// The object which is saved as it is can be read
			require.NoError(t, store.Put(t.Context(), "plain", newTestObject(t, "plain", "value")))
			if base != nil {
				requireValue(t, c, "plain", "value")
			}
		})
	}

	t.Run("Encryption is not set later", func(t *testing.T) {
		store := tcache.NewRemoteCache[*Object]()
		c := NewEncryptedRemoteCache(store, encryption.NewSet(a))

		require.NoError(t, c.Put(t.Context(), "key", newTestObject(t, "key", "value")))

		c.SetEncryption(nil)

		require.Error(t, c.Put(t.Context(), "other", newTestObject(t, "other", "value")))

		_, _, err := c.Get(t.Context(), "key")
		require.True(t, IsEncryptionError(err))
	})

	t.Run("Object is not set", func(t *testing.T) {
		c := NewEncryptedRemoteCache(tcache.NewRemoteCache[*Object](), encryption.NewSet(a))

		require.Error(t, c.Put(t.Context(), "key", nil))
	})

	t.Run("The secret has 32 bytes", func(t *testing.T) {
		c := NewEncryptedRemoteCache(tcache.NewRemoteCache[*Object](), testBase{Base: encryption.NewSet(a), secrets: &secrets})

		require.NoError(t, c.Put(t.Context(), "key", newTestObject(t, "key", "value")))
		require.Len(t, secrets, 1)
		require.Len(t, secrets[0], 32)
	})
}

// Test_EncryptedRemoteCache_Stored checks what is saved, and what is done with stored objects which are not valid
func Test_EncryptedRemoteCache_Stored(t *testing.T) {
	a := newTestToken(t, "a")

	store := tcache.NewRemoteCache[*Object]()
	c := NewEncryptedRemoteCache(store, encryption.NewSet(a))

	t.Run("The time to live is saved with the encrypted object", func(t *testing.T) {
		expires := meta.NewTime(time.Unix(2000, 0))

		obj := newTestObject(t, "ttl", "value")
		obj.TTL = &expires
		obj.Meta.Expires = &expires

		require.NoError(t, c.Put(t.Context(), "ttl", obj))

		stored, exists, err := c.Stored(t.Context(), "ttl")
		require.NoError(t, err)
		require.True(t, exists)
		require.True(t, stored.Object.Object.MessageIs(&pbMetaV1.EncryptedStoreObject{}))
		require.NotNil(t, stored.TTL)
		require.Equal(t, expires.Unix(), stored.TTL.Unix())
		require.Equal(t, expires.Unix(), stored.Expires().Unix())
	})

	t.Run("The object which the cache keeps in memory stays encrypted", func(t *testing.T) {
		shared := sharedCache{RemoteCache: store, objects: map[string]*Object{}}
		sc := NewEncryptedRemoteCache(shared, encryption.NewSet(a))

		require.NoError(t, sc.Put(t.Context(), "shared", newTestObject(t, "shared", "value")))

		requireValue(t, sc, "shared", "value")
		requireValue(t, sc, "shared", "value")

		require.True(t, shared.objects["shared"].Object.Object.MessageIs(&pbMetaV1.EncryptedStoreObject{}))
	})

	t.Run("Broken encrypted object", func(t *testing.T) {
		object, err := anypb.New(&pbMetaV1.EncryptedStoreObject{})
		require.NoError(t, err)
		object.Value = []byte("broken")

		require.NoError(t, store.Put(t.Context(), "broken", &Object{Key: "broken", Object: ObjectProto{Object: object}}))

		_, _, err = c.Get(t.Context(), "broken")
		require.True(t, IsEncryptionError(err))
	})

	t.Run("Encrypted content which is not an object", func(t *testing.T) {
		require.NoError(t, c.Put(t.Context(), "content", newTestObject(t, "content", "value")))

		object := requireSets(t, store, "content", a)

		secret, err := encryption.NewSet(a).Decrypt(t.Context(), object.GetEncryption())
		require.NoError(t, err)

		other, err := encryption.NewSet(a).Encrypt(t.Context(), secret)
		require.NoError(t, err)

		// The sets of another object do not decrypt this one
		replaced, err := anypb.New(&pbMetaV1.EncryptedStoreObject{Encryption: other, Object: []byte("not encrypted with the secret")})
		require.NoError(t, err)
		require.NoError(t, store.Put(t.Context(), "content", &Object{Key: "content", Object: ObjectProto{Object: replaced}}))

		_, _, err = c.Get(t.Context(), "content")
		require.True(t, IsEncryptionError(err))
	})
}

// Test_EncryptedRemoteCache_Required checks the objects which are not encrypted once the encryption is required
func Test_EncryptedRemoteCache_Required(t *testing.T) {
	a := newTestToken(t, "a")

	store := tcache.NewRemoteCache[*Object]()
	require.NoError(t, store.Put(t.Context(), "plain", newTestObject(t, "plain", "value")))
	require.NoError(t, store.Put(t.Context(), "empty", &Object{Key: "empty"}))

	c := NewEncryptedRemoteCache(store, encryption.NewSet(a))
	require.NoError(t, c.Put(t.Context(), "key", newTestObject(t, "key", "value")))

	requireValue(t, c, "plain", "value")

	c.SetRequired(true)

	_, exists, err := c.Get(t.Context(), "plain")
	require.True(t, encryption.IsNotEncryptedError(err))
	require.True(t, IsEncryptionError(err))
	require.False(t, exists)

	requireValue(t, c, "key", "value")

	// An object without content has nothing to encrypt
	_, exists, err = c.Get(t.Context(), "empty")
	require.NoError(t, err)
	require.True(t, exists)

	t.Run("Not while the encryption is disabled", func(t *testing.T) {
		u := NewEncryptedRemoteCache(store, encryption.NewUnencrypted())
		u.SetRequired(true)

		requireValue(t, u, "plain", "value")
	})

	t.Run("Readable once the object is saved again", func(t *testing.T) {
		require.NoError(t, c.Put(t.Context(), "plain", newTestObject(t, "plain", "value")))

		requireValue(t, c, "plain", "value")
		requireSets(t, store, "plain", a)
	})

	c.SetRequired(false)
	requireValue(t, c, "plain", "value")
}

// Test_EncryptedRemoteCache_Retired checks that the objects which are saved again do not depend on a retired key
func Test_EncryptedRemoteCache_Retired(t *testing.T) {
	a, b := newTestToken(t, "a"), newTestToken(t, "b")

	store := tcache.NewRemoteCache[*Object]()

	c := NewEncryptedRemoteCache(store, encryption.NewSet(a))
	require.NoError(t, c.Put(t.Context(), "key", newTestObject(t, "key", "value")))
	requireSets(t, store, "key", a)

	// The retired key still reads the objects, but the new and the changed ones do not depend on it
	c.SetEncryption(encryption.NewSet(b, encryption.NewDecryptOnly(a)))
	requireValue(t, c, "key", "value")

	require.NoError(t, c.Put(t.Context(), "new", newTestObject(t, "new", "value")))
	requireSets(t, store, "new", b)

	obj, _, err := c.Get(t.Context(), "key")
	require.NoError(t, err)
	require.NoError(t, c.Put(t.Context(), "key", obj))
	requireSets(t, store, "key", b)

	// The key is not needed anymore
	c.SetEncryption(encryption.NewSet(b))
	requireValue(t, c, "key", "value")
	requireValue(t, c, "new", "value")
}

// Test_EncryptedRemoteCache_Create checks that the object which is created only if it does not exist is encrypted as the
// saved one
func Test_EncryptedRemoteCache_Create(t *testing.T) {
	a := newTestToken(t, "a")

	store := tcache.NewRemoteCache[*Object]()

	c := NewEncryptedRemoteCache(store, encryption.NewSet(a))

	created, err := c.Create(t.Context(), "key", newTestObject(t, "key", "very-secret-value"))
	require.NoError(t, err)
	require.True(t, created)

	requireValue(t, c, "key", "very-secret-value")
	requireSets(t, store, "key", a)

	stored, exists, err := store.Get(t.Context(), "key")
	require.NoError(t, err)
	require.True(t, exists)

	data, err := json.Marshal(stored)
	require.NoError(t, err)
	require.NotContains(t, string(data), "very-secret-value")

	t.Run("The existing object is not changed", func(t *testing.T) {
		created, err := c.Create(t.Context(), "key", newTestObject(t, "key", "other"))
		require.NoError(t, err)
		require.False(t, created)

		requireValue(t, c, "key", "very-secret-value")

		current, _, err := store.Get(t.Context(), "key")
		require.NoError(t, err)
		require.Equal(t, stored.Object.Object.GetValue(), current.Object.Object.GetValue())
	})

	t.Run("The object is not created if it can not be encrypted", func(t *testing.T) {
		broken := NewEncryptedRemoteCache(store, encryption.NewSet())

		created, err := broken.Create(t.Context(), "broken", newTestObject(t, "broken", "value"))
		require.True(t, IsEncryptionError(err))
		require.False(t, created)

		created, err = c.Create(t.Context(), "nil", nil)
		require.Error(t, err)
		require.False(t, created)

		for _, key := range []string{"broken", "nil"} {
			_, exists, err := store.Get(t.Context(), key)
			require.NoError(t, err)
			require.False(t, exists)
		}
	})

	t.Run("The object is created as it is with the disabled encryption", func(t *testing.T) {
		created, err := NewEncryptedRemoteCache(store, encryption.NewUnencrypted()).Create(t.Context(), "plain", newTestObject(t, "plain", "value"))
		require.NoError(t, err)
		require.True(t, created)

		requireValue(t, store, "plain", "value")
	})
}

// Test_EncryptedRemoteCache_Move checks that an object is moved only if it can be read
func Test_EncryptedRemoteCache_Move(t *testing.T) {
	a, other := newTestToken(t, "a"), newTestToken(t, "other")

	store := tcache.NewRemoteCache[*Object]()

	require.NoError(t, NewEncryptedRemoteCache(store, encryption.NewSet(a)).Put(t.Context(), "from", newTestObject(t, "from", "value")))

	c := NewEncryptedRemoteCache(store, encryption.NewSet(other))

	_, err := c.Move(t.Context(), "from", "to", "")
	require.True(t, IsEncryptionError(err))
	require.True(t, encryption.IsNoEncryptionError(err))

	_, exists, err := store.Get(t.Context(), "from")
	require.NoError(t, err)
	require.True(t, exists)

	_, exists, err = store.Get(t.Context(), "to")
	require.NoError(t, err)
	require.False(t, exists)

	t.Run("Missing object", func(t *testing.T) {
		result, err := c.Move(t.Context(), "missing", "to", "")
		require.NoError(t, err)
		require.Equal(t, cache.MoveResultSourceNotFound, result)
	})

	t.Run("Disabled encryption does not read the object", func(t *testing.T) {
		u := NewEncryptedRemoteCache(store, encryption.NewUnencrypted())

		result, err := u.Move(t.Context(), "from", "to", "")
		require.NoError(t, err)
		require.Equal(t, cache.MoveResultMoved, result)
	})
}

func Test_Errors(t *testing.T) {
	inner := encryption.NewNoEncryptionError()

	err := newEncryptionError("key", true, inner)
	require.EqualError(t, err, "Unable to decrypt object key: No matching encryption is configured")
	require.True(t, IsEncryptionError(err))
	require.True(t, IsEncryptionError(errors.Wrapf(err, "wrapped")))
	require.True(t, encryption.IsNoEncryptionError(err))
	require.False(t, IsNotAllowedError(err))

	require.EqualError(t, newEncryptionError("key", false, inner), "Unable to encrypt object key: No matching encryption is configured")

	notAllowed := newNotAllowedError("type")
	require.EqualError(t, notAllowed, `Object of type "type" is not allowed`)
	require.True(t, IsNotAllowedError(notAllowed))
	require.False(t, IsEncryptionError(notAllowed))

	// The type which is not allowed is not reported as a failed encryption
	require.True(t, IsNotAllowedError(newEncryptionError("key", false, notAllowed)))
	require.False(t, IsEncryptionError(newEncryptionError("key", false, notAllowed)))

	require.False(t, IsEncryptionError(nil))
	require.False(t, IsEncryptionError(inner))
}
