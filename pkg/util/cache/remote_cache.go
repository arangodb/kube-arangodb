//
// DISCLAIMER
//
// Copyright 2025-2026 ArangoDB GmbH, Cologne, Germany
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
	"net/url"
	"time"

	adbDriverV2 "github.com/arangodb/go-driver/v2/arangodb"
	adbDriverV2Shared "github.com/arangodb/go-driver/v2/arangodb/shared"

	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

type RemoteCacheObject interface {
	SetKey(string)
	GetKey() string

	Expires() time.Time
}

type RemoteCacheObjectRev interface {
	RemoteCacheObject

	GetRev() string
}

func GetRemoteCacheObjectRev(in RemoteCacheObject) string {
	if v, ok := in.(RemoteCacheObjectRev); ok {
		return v.GetRev()
	}

	return ""
}

func NewRemoteCacheWithTTL[T RemoteCacheObject](collection Object[adbDriverV2.Collection], ttl time.Duration) RemoteCache[T] {
	r := &remoteCache[T]{
		collection: collection,
	}

	r.cache = NewCacheWithTTL[string, T](r.cacheRead, ttl)

	return r
}

func NewRemoteCache[T RemoteCacheObject](collection Object[adbDriverV2.Collection]) RemoteCache[T] {
	return NewRemoteCacheWithTTL[T](collection, time.Minute)
}

type RemoteCache[T RemoteCacheObject] interface {
	// Put puts the key in the cache
	Put(ctx context.Context, key string, obj T) error

	// Create puts the key in the cache only if it does not exist yet, the existing object is not changed
	// Returns Created, Error
	Create(ctx context.Context, key string, obj T) (bool, error)

	// Get gets the key from the cache
	// Returns T, Exists, Error
	Get(ctx context.Context, key string) (T, bool, error)

	// Remove removed the key from the cache
	// Returns Removed, Error
	Remove(ctx context.Context, key string) (bool, error)

	// Move atomically renames the object from one key to another within a single transaction.
	// When rev is not empty, the source object revision is verified as a precondition.
	// Returns the outcome of the operation (see MoveResult) and an error for infrastructure failures.
	Move(ctx context.Context, from, to, rev string) (MoveResult, error)

	// Invalidate invalidates internal cache
	Invalidate(ctx context.Context, key string)

	// List lists the keys matching predicate from the server
	// Always misses the cache
	List(ctx context.Context, size int, prefix string) (util.NextIterator[[]string], error)

	// Init inits the cache
	Init(ctx context.Context) error
}

type remoteCache[T RemoteCacheObject] struct {
	collection Object[adbDriverV2.Collection]

	cache Cache[string, T]
}

func (r *remoteCache[T]) Init(ctx context.Context) error {
	return r.collection.Init(ctx)
}

func (r *remoteCache[T]) Put(ctx context.Context, key string, obj T) error {
	if k := obj.GetKey(); k != key {
		return errors.Errorf("Invalid key in the object. Got %s, expected %s", k, key)
	}

	client, err := r.collection.Get(ctx)
	if err != nil {
		return err
	}

	if _, err := client.UpdateDocumentWithOptions(ctx, url.QueryEscape(key), obj, &adbDriverV2.CollectionDocumentUpdateOptions{
		// Ignore the revision if it is not set
		IgnoreRevs: util.NewType(GetRemoteCacheObjectRev(obj) == ""),
	}); err != nil {
		if !adbDriverV2Shared.IsNotFound(err) {
			return err
		}

		if _, err := client.CreateDocumentWithOptions(ctx, obj, &adbDriverV2.CollectionDocumentCreateOptions{
			IgnoreRevs: util.NewType(GetRemoteCacheObjectRev(obj) == ""),
		}); err != nil {
			return err
		}
	}

	return nil
}

func (r *remoteCache[T]) Create(ctx context.Context, key string, obj T) (bool, error) {
	if k := obj.GetKey(); k != key {
		return false, errors.Errorf("Invalid key in the object. Got %s, expected %s", k, key)
	}

	client, err := r.collection.Get(ctx)
	if err != nil {
		return false, err
	}

	// The document is only inserted, which is refused by the unique key if it exists. Any other conflict, like the one
	// of the concurrent writes, does not say that it exists, so it is returned as an error.
	if _, err := client.CreateDocumentWithOptions(ctx, obj, &adbDriverV2.CollectionDocumentCreateOptions{}); err != nil {
		if adbDriverV2Shared.IsArangoErrorWithErrorNum(err, adbDriverV2Shared.ErrArangoUniqueConstraintViolated) {
			return false, nil
		}

		return false, err
	}

	// The object which was read before, and is gone meanwhile, is not the created one
	r.cache.Invalidate(key)

	return true, nil
}

func (r *remoteCache[T]) cacheRead(ctx context.Context, key string) (T, time.Time, error) {
	client, err := r.collection.Get(ctx)
	if err != nil {
		return util.Default[T](), util.Default[time.Time](), err
	}

	var z T
	if _, err := client.ReadDocument(ctx, url.QueryEscape(key), &z); err != nil {
		return util.Default[T](), util.Default[time.Time](), err
	}

	return z, z.Expires(), nil
}

func (r *remoteCache[T]) Get(ctx context.Context, key string) (T, bool, error) {
	obj, err := r.cache.Get(ctx, key)
	if err != nil {
		if adbDriverV2Shared.IsNotFound(err) {
			return util.Default[T](), false, nil
		}

		return util.Default[T](), false, err
	}

	return obj, true, nil
}

func (r *remoteCache[T]) Invalidate(ctx context.Context, key string) {
	r.cache.Invalidate(key)
}

func (r *remoteCache[T]) Remove(ctx context.Context, key string) (bool, error) {
	client, err := r.collection.Get(ctx)
	if err != nil {
		return false, err
	}

	if _, err := client.DeleteDocumentWithOptions(ctx, url.QueryEscape(key), &adbDriverV2.CollectionDocumentDeleteOptions{}); err != nil {
		if !adbDriverV2Shared.IsNotFound(err) {
			return false, err
		}

		return false, nil
	}

	r.cache.Invalidate(key)

	return true, nil
}
