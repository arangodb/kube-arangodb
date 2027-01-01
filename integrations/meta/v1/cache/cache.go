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
	"crypto/rand"
	"sync"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	"github.com/arangodb/kube-arangodb/integrations/meta/v1/encryption"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	"github.com/arangodb/kube-arangodb/pkg/util/crypto"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

// secretSize is the size of the random secret each object is encrypted with.
const secretSize = 32

// EncryptedRemoteCache is the RemoteCache which encrypts the content of the objects.
type EncryptedRemoteCache interface {
	cache.RemoteCache[*Object]

	// SetEncryption replaces the encryption. The calls which are already running can still use the previous one.
	SetEncryption(encryption encryption.Base)

	// SetRequired defines if an object which is not encrypted is refused when it is read. It is meant for the time after
	// all objects were encrypted, and has no effect while the encryption is disabled.
	SetRequired(required bool)

	// Stored returns the object as it is saved, without decrypting it.
	Stored(ctx context.Context, key string) (*Object, bool, error)
}

// NewEncryptedRemoteCache returns the EncryptedRemoteCache which encrypts the content of the objects before they are saved in
// the given cache, and decrypts it once they are read. The objects are saved as they are only with the encryption of
// encryption.NewUnencrypted. With any other encryption an object is either encrypted or not saved. The objects which are
// not encrypted can be read, unless the encryption is required, see SetRequired.
func NewEncryptedRemoteCache(cache cache.RemoteCache[*Object], encryption encryption.Base) EncryptedRemoteCache {
	return &encryptedRemoteCache{
		RemoteCache: cache,
		encryption:  encryption,
	}
}

// encryptedRemoteCache overrides only the functions which save and read the content of the objects.
type encryptedRemoteCache struct {
	cache.RemoteCache[*Object]

	lock sync.RWMutex

	encryption encryption.Base

	required bool
}

func (e *encryptedRemoteCache) SetEncryption(encryption encryption.Base) {
	e.lock.Lock()
	defer e.lock.Unlock()

	e.encryption = encryption
}

func (e *encryptedRemoteCache) SetRequired(required bool) {
	e.lock.Lock()
	defer e.lock.Unlock()

	e.required = required
}

// getEncryption returns the current encryption, and tells if an object which is not encrypted is refused
func (e *encryptedRemoteCache) getEncryption() (encryption.Base, bool, error) {
	e.lock.RLock()
	defer e.lock.RUnlock()

	if e.encryption == nil {
		return nil, false, errors.Errorf("Encryption is not set")
	}

	return e.encryption, e.required && !encryption.IsUnencrypted(e.encryption), nil
}

func (e *encryptedRemoteCache) Put(ctx context.Context, key string, obj *Object) error {
	if obj == nil {
		return errors.Errorf("Object %s is not set", key)
	}

	object, err := e.encrypt(ctx, obj.Object.Object)
	if err != nil {
		return newEncryptionError(key, false, err)
	}

	return e.RemoteCache.Put(ctx, key, withObject(obj, object))
}

func (e *encryptedRemoteCache) Create(ctx context.Context, key string, obj *Object) (bool, error) {
	if obj == nil {
		return false, errors.Errorf("Object %s is not set", key)
	}

	object, err := e.encrypt(ctx, obj.Object.Object)
	if err != nil {
		return false, newEncryptionError(key, false, err)
	}

	return e.RemoteCache.Create(ctx, key, withObject(obj, object))
}

func (e *encryptedRemoteCache) Get(ctx context.Context, key string) (*Object, bool, error) {
	obj, exists, err := e.RemoteCache.Get(ctx, key)
	if err != nil || !exists || obj == nil {
		return obj, exists, err
	}

	object, err := e.decrypt(ctx, obj.Object.Object)
	if err != nil {
		return nil, false, newEncryptionError(key, true, err)
	}

	return withObject(obj, object), true, nil
}

func (e *encryptedRemoteCache) Stored(ctx context.Context, key string) (*Object, bool, error) {
	return e.RemoteCache.Get(ctx, key)
}

// Move decrypts the object before it is moved, if the encryption is enabled. The content of the object is not changed by
// the move, so a caller which reads it afterwards does not fail once the object is moved already.
func (e *encryptedRemoteCache) Move(ctx context.Context, from, to, rev string) (cache.MoveResult, error) {
	if base, _, err := e.getEncryption(); err == nil && !encryption.IsUnencrypted(base) {
		if _, _, err := e.Get(ctx, from); err != nil {
			return cache.MoveResultSourceNotFound, err
		}
	}

	return e.RemoteCache.Move(ctx, from, to, rev)
}

func (e *encryptedRemoteCache) encrypt(ctx context.Context, in *anypb.Any) (*anypb.Any, error) {
	if in == nil {
		return nil, nil
	}

	if in.MessageIs(&pbMetaV1.EncryptedStoreObject{}) {
		// Only the cache creates this type. Otherwise the object of the client could be taken for the encrypted one
		return nil, newNotAllowedError(in.GetTypeUrl())
	}

	base, _, err := e.getEncryption()
	if err != nil {
		return nil, err
	}

	if encryption.IsUnencrypted(base) {
		return in, nil
	}

	secret := make([]byte, secretSize)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}

	// Any error fails the call: the object is not saved as it is, e.g. if the encryption has no key, or if it is not
	// available
	sets, err := base.Encrypt(ctx, secret)
	if err != nil {
		return nil, err
	}

	data, err := proto.Marshal(in)
	if err != nil {
		return nil, err
	}

	encrypted, err := crypto.EncryptionKey(secret).Encrypt(data)
	if err != nil {
		return nil, err
	}

	return anypb.New(&pbMetaV1.EncryptedStoreObject{
		Encryption: sets,
		Object:     encrypted,
	})
}

func (e *encryptedRemoteCache) decrypt(ctx context.Context, in *anypb.Any) (*anypb.Any, error) {
	if !in.MessageIs(&pbMetaV1.EncryptedStoreObject{}) {
		if in != nil {
			if _, required, err := e.getEncryption(); err != nil {
				return nil, err
			} else if required {
				return nil, encryption.NewNotEncryptedError()
			}
		}

		return in, nil
	}

	base, _, err := e.getEncryption()
	if err != nil {
		return nil, err
	}

	var object pbMetaV1.EncryptedStoreObject
	if err := in.UnmarshalTo(&object); err != nil {
		return nil, err
	}

	secret, err := base.Decrypt(ctx, object.GetEncryption())
	if err != nil {
		return nil, err
	}

	data, err := crypto.EncryptionKey(secret).Decrypt(object.GetObject())
	if err != nil {
		return nil, err
	}

	var out anypb.Any
	if err := proto.Unmarshal(data, &out); err != nil {
		return nil, err
	}

	return &out, nil
}

// withObject returns a copy of the object with the new content, so the content of the original one, which can be shared
// with the cache or the caller, is not changed. The other fields of the copy are the ones of the original.
func withObject(in *Object, object *anypb.Any) *Object {
	out := *in

	out.Object.Object = object

	return &out
}
