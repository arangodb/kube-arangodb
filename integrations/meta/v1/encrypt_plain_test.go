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

package v1

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	tcache "github.com/arangodb/kube-arangodb/pkg/util/tests/cache"
)

func tokenSecret() *pbMetaV1.ObjectSecret {
	return &pbMetaV1.ObjectSecret{Secret: &pbMetaV1.ObjectSecret_Token{Token: &pbMetaV1.ObjectSecretToken{Token: "P@ssw0rd"}}}
}

// A request without a secret cannot change, delete or move an encrypted object.
func Test_Encrypted_WithoutSecret(t *testing.T) {
	ctx := t.Context()
	store := tcache.NewRemoteCache[*Object]()
	client := Client(t, store, ctx)

	_, err := client.Set(ctx, &pbMetaV1.SetRequest{Key: "a", Object: mustAny(t, "1"), Secret: tokenSecret()})
	require.NoError(t, err)
	stored, _, err := store.Get(ctx, "a")
	require.NoError(t, err)

	encrypted, err := tokenSecret().Encrypt(mustAny(t, "2"))
	require.NoError(t, err)

	set := func(req *pbMetaV1.SetRequest) func() (*pbMetaV1.ObjectResponse, error) {
		return func() (*pbMetaV1.ObjectResponse, error) { return client.Set(ctx, req) }
	}

	for name, tc := range map[string]struct {
		call func() (*pbMetaV1.ObjectResponse, error)
		err  string
	}{
		"Set without an object": {
			call: set(&pbMetaV1.SetRequest{Key: "a"}),
			err:  "Decryption failed: Object encrypted, but secret is missing",
		},
		"Set with an empty secret": {
			call: set(&pbMetaV1.SetRequest{Key: "a", Secret: &pbMetaV1.ObjectSecret{}}),
			err:  "Decryption failed: Object encrypted, but secret is missing",
		},
		"Set with another object": {
			call: set(&pbMetaV1.SetRequest{Key: "a", Object: mustAny(t, "2")}),
			err:  "Decryption failed: Object encrypted, but secret is missing",
		},
		"Set with an encrypted object": {
			call: set(&pbMetaV1.SetRequest{Key: "b", Object: encrypted}),
			err:  "Encryption failed: Object encrypted, but secret is missing",
		},
		"Delete": {
			call: func() (*pbMetaV1.ObjectResponse, error) {
				_, err := client.Delete(ctx, &pbMetaV1.ObjectRequest{Key: "a"})
				return nil, err
			},
			err: "Decryption failed: Object encrypted, but secret is missing",
		},
		"Delete with an empty secret": {
			call: func() (*pbMetaV1.ObjectResponse, error) {
				_, err := client.Delete(ctx, &pbMetaV1.ObjectRequest{Key: "a", Secret: &pbMetaV1.ObjectSecret{}})
				return nil, err
			},
			err: "Decryption failed: Object encrypted, but secret is missing",
		},
		"Move": {
			call: func() (*pbMetaV1.ObjectResponse, error) {
				return client.Move(ctx, &pbMetaV1.MoveRequest{Source: "a", Destination: "b"})
			},
			err: "Decryption failed: Object encrypted, but secret is missing",
		},
	} {
		t.Run(name, func(t *testing.T) {
			resp, err := tc.call()
			require.EqualError(t, err, "rpc error: code = FailedPrecondition desc = "+tc.err)
			require.Nil(t, resp)

			got, _, err := store.Get(ctx, "a")
			require.NoError(t, err)
			require.Equal(t, stored, got)
			_, exists, err := store.Get(ctx, "b")
			require.NoError(t, err)
			require.False(t, exists)
		})
	}

	_, err = client.Delete(ctx, &pbMetaV1.ObjectRequest{Key: "a", Secret: tokenSecret()})
	require.NoError(t, err)
	_, err = client.Delete(ctx, &pbMetaV1.ObjectRequest{Key: "a"})
	require.Equal(t, codes.NotFound, status.Code(err))
}

// racingCache stores an encrypted object after the check and before the write.
type racingCache struct {
	cache.RemoteCache[*Object]

	object *Object
}

// Put stores the encrypted object instead, as if it was written last.
func (r racingCache) Put(ctx context.Context, key string, _ *Object) error {
	return r.RemoteCache.Put(ctx, key, r.object)
}

func (r racingCache) Move(ctx context.Context, from, to, rev string) (cache.MoveResult, error) {
	if err := r.RemoteCache.Put(ctx, from, r.object); err != nil {
		return cache.MoveResultMoved, err
	}

	return r.RemoteCache.Move(ctx, from, to, rev)
}

func Test_Encrypted_WithoutSecret_Race(t *testing.T) {
	ctx := t.Context()
	store := tcache.NewRemoteCache[*Object]()

	object, err := tokenSecret().Encrypt(mustAny(t, "2"))
	require.NoError(t, err)
	encrypted := &Object{Key: "a", Rev: util.NewType("r2"), Object: ObjectProto{Object: object}}
	client := Client(t, racingCache{RemoteCache: store, object: encrypted}, ctx)

	plain := &Object{Key: "a", Rev: util.NewType("r1"), Object: ObjectProto{Object: mustAny(t, "1")}}
	require.NoError(t, store.Put(ctx, "a", plain))

	resp, err := client.Set(ctx, &pbMetaV1.SetRequest{Key: "a"})
	require.EqualError(t, err, "rpc error: code = FailedPrecondition desc = Decryption failed: Object encrypted, but secret is missing")
	require.Nil(t, resp)

	require.NoError(t, store.Put(ctx, "a", plain))

	resp, err = client.Move(ctx, &pbMetaV1.MoveRequest{Source: "a", Destination: "b"})
	require.EqualError(t, err, "rpc error: code = FailedPrecondition desc = Key a cannot be moved with revision r1")
	require.Nil(t, resp)

	require.NoError(t, store.Put(ctx, "a", plain))

	resp, err = client.Move(ctx, &pbMetaV1.MoveRequest{Source: "a", Destination: "b", Revision: util.NewType("r0")})
	require.EqualError(t, err, "rpc error: code = FailedPrecondition desc = Key a cannot be moved with revision r0")
	require.Nil(t, resp)

	_, exists, err := store.Get(ctx, "b")
	require.NoError(t, err)
	require.False(t, exists)

	require.NoError(t, store.Put(ctx, "a", plain))

	// An empty revision moves what is stored at that moment, so the answer is refused
	resp, err = client.Move(ctx, &pbMetaV1.MoveRequest{Source: "a", Destination: "b", Revision: util.NewType("")})
	require.EqualError(t, err, "rpc error: code = FailedPrecondition desc = Decryption failed: Object encrypted, but secret is missing")
	require.Nil(t, resp)
}

// staleCache serves an old copy until it is invalidated, like the cache of an object with a TTL.
type staleCache struct {
	cache.RemoteCache[*Object]

	stale *Object
}

func (s *staleCache) Get(ctx context.Context, key string) (*Object, bool, error) {
	if s.stale != nil {
		return s.stale, true, nil
	}

	return s.RemoteCache.Get(ctx, key)
}

func (s *staleCache) Invalidate(ctx context.Context, key string) {
	s.stale = nil
}

func Test_Encrypted_WithoutSecret_StaleCache(t *testing.T) {
	ctx := t.Context()

	object, err := tokenSecret().Encrypt(mustAny(t, "2"))
	require.NoError(t, err)

	store := &staleCache{RemoteCache: tcache.NewRemoteCache[*Object](), stale: &Object{Key: "a", Object: ObjectProto{Object: mustAny(t, "1")}}}
	require.NoError(t, store.Put(ctx, "a", &Object{Key: "a", Object: ObjectProto{Object: object}}))

	_, err = Client(t, store, ctx).Delete(ctx, &pbMetaV1.ObjectRequest{Key: "a"})
	require.EqualError(t, err, "rpc error: code = FailedPrecondition desc = Decryption failed: Object encrypted, but secret is missing")
}
