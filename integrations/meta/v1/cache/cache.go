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
}

// NewEncryptedRemoteCache returns the EncryptedRemoteCache which encrypts the content of the objects before they are saved in the given
// cache, and decrypts it once they are read. If the encryption returns the NoEncryptionError, the objects are saved unencrypted,
// so it has to be validated before. The unencrypted objects can always be read.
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
}

func (e *encryptedRemoteCache) SetEncryption(encryption encryption.Base) {
	e.lock.Lock()
	defer e.lock.Unlock()

	e.encryption = encryption
}

func (e *encryptedRemoteCache) getEncryption() encryption.Base {
	e.lock.RLock()
	defer e.lock.RUnlock()

	return e.encryption
}

func (e *encryptedRemoteCache) Put(ctx context.Context, key string, obj *Object) error {
	object, err := e.encrypt(ctx, obj.Object.Object)
	if err != nil {
		return errors.Wrapf(err, "Unable to encrypt object %s", key)
	}

	return e.RemoteCache.Put(ctx, key, withObject(obj, object))
}

func (e *encryptedRemoteCache) Get(ctx context.Context, key string) (*Object, bool, error) {
	obj, exists, err := e.RemoteCache.Get(ctx, key)
	if err != nil || !exists {
		return obj, exists, err
	}

	object, err := e.decrypt(ctx, obj.Object.Object)
	if err != nil {
		return nil, false, errors.Wrapf(err, "Unable to decrypt object %s", key)
	}

	return withObject(obj, object), true, nil
}

func (e *encryptedRemoteCache) encrypt(ctx context.Context, in *anypb.Any) (*anypb.Any, error) {
	if in == nil {
		return nil, nil
	}

	if in.MessageIs(&pbMetaV1.EncryptedStoreObject{}) {
		// Only the cache creates this type. Otherwise the object of the client could be taken for the encrypted one
		return nil, errors.Errorf("Object of type %s is not allowed", in.GetTypeUrl())
	}

	secret := make([]byte, secretSize)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}

	sets, err := e.getEncryption().Encrypt(ctx, secret)
	if err != nil {
		if encryption.IsNoEncryptionError(err) {
			return in, nil
		}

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
		return in, nil
	}

	var object pbMetaV1.EncryptedStoreObject
	if err := in.UnmarshalTo(&object); err != nil {
		return nil, err
	}

	secret, err := e.getEncryption().Decrypt(ctx, object.GetEncryption())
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

// withObject returns a copy of the object with the new content. The original one can be shared with the cache or the caller.
func withObject(in *Object, object *anypb.Any) *Object {
	out := *in

	out.Object.Object = object

	return &out
}
