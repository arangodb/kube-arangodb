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

package v1

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/wrapperspb"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	tcache "github.com/arangodb/kube-arangodb/pkg/util/tests/cache"
)

func requireString(t *testing.T, resp *pbMetaV1.ObjectResponse, value string) {
	var v wrapperspb.StringValue
	require.NoError(t, resp.GetObject().UnmarshalTo(&v))
	require.Equal(t, value, v.GetValue())
}

// Test_Create checks the Set call which saves the object only if it does not exist yet, against the in-memory cache, so
// it runs without a live ArangoDB.
func Test_Create(t *testing.T) {
	ctx, c := context.WithCancel(context.Background())
	defer c()

	client := Client(t, tcache.NewRemoteCache[*Object](), ctx)

	t.Run("The object which does not exist is saved", func(t *testing.T) {
		resp, err := client.Set(ctx, &pbMetaV1.SetRequest{Key: "key", Object: mustAny(t, "first"), Create: util.NewType(true)})
		require.NoError(t, err)
		requireString(t, resp, "first")
	})

	t.Run("The existing object is not changed", func(t *testing.T) {
		_, err := client.Set(ctx, &pbMetaV1.SetRequest{Key: "key", Object: mustAny(t, "second"), Create: util.NewType(true)})
		require.Equal(t, codes.AlreadyExists, status.Code(err))

		resp, err := client.Get(ctx, &pbMetaV1.ObjectRequest{Key: "key"})
		require.NoError(t, err)
		requireString(t, resp, "first")
	})

	t.Run("The object is overwritten without the create", func(t *testing.T) {
		for _, create := range []*bool{nil, util.NewType(false)} {
			resp, err := client.Set(ctx, &pbMetaV1.SetRequest{Key: "key", Object: mustAny(t, "overwritten"), Create: create})
			require.NoError(t, err)
			requireString(t, resp, "overwritten")
		}
	})

	t.Run("The revision cannot be used together with the create", func(t *testing.T) {
		for _, key := range []string{"key", "missing"} {
			_, err := client.Set(ctx, &pbMetaV1.SetRequest{Key: key, Object: mustAny(t, "value"), Create: util.NewType(true), Revision: util.NewType("rev")})
			require.Equal(t, codes.InvalidArgument, status.Code(err))
		}

		_, err := client.Get(ctx, &pbMetaV1.ObjectRequest{Key: "missing"})
		require.Equal(t, codes.NotFound, status.Code(err))

		// The revision is still used if the create is disabled
		_, err = client.Set(ctx, &pbMetaV1.SetRequest{Key: "key", Object: mustAny(t, "value"), Create: util.NewType(false), Revision: util.NewType("rev")})
		require.NoError(t, err)
	})

	t.Run("The removed object can be created again", func(t *testing.T) {
		_, err := client.Delete(ctx, &pbMetaV1.ObjectRequest{Key: "key"})
		require.NoError(t, err)

		resp, err := client.Set(ctx, &pbMetaV1.SetRequest{Key: "key", Object: mustAny(t, "again"), Create: util.NewType(true)})
		require.NoError(t, err)
		requireString(t, resp, "again")
	})

	t.Run("The object is created with the TTL", func(t *testing.T) {
		resp, err := client.Set(ctx, &pbMetaV1.SetRequest{Key: "ttl", Object: mustAny(t, "value"), Create: util.NewType(true), Ttl: durationpb.New(time.Hour)})
		require.NoError(t, err)
		require.NotNil(t, resp.GetMeta().GetExpires())
		require.WithinDuration(t, time.Now().Add(time.Hour), resp.GetMeta().GetExpires().AsTime(), time.Minute)
	})

	t.Run("Only one of the concurrent calls creates the object", func(t *testing.T) {
		const calls = 16

		results := make([]error, calls)

		var wg sync.WaitGroup

		for id := range results {
			wg.Add(1)

			go func() {
				defer wg.Done()

				_, results[id] = client.Set(ctx, &pbMetaV1.SetRequest{Key: "concurrent", Object: mustAny(t, "value"), Create: util.NewType(true)})
			}()
		}

		wg.Wait()

		created := 0

		for _, err := range results {
			if err == nil {
				created++
				continue
			}

			require.Equal(t, codes.AlreadyExists, status.Code(err))
		}

		require.Equal(t, 1, created)
	})
}

// Test_Create_Collection checks the Create against the collection of ArangoDB, where the unique key refuses the second
// object.
func Test_Create_Collection(t *testing.T) {
	collection := GetCacheObjectForKVStore(t)

	c := cache.NewRemoteCache[*Object](collection)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	require.NoError(t, c.Init(ctx))

	object := func(key, payload string) *Object {
		return &Object{
			Key:    key,
			Meta:   &ObjectMeta{Updated: meta.Now()},
			Object: ObjectProto{Object: mustAny(t, payload)},
		}
	}

	requireObject := func(key, payload string) *Object {
		c.Invalidate(ctx, key)

		got, exists, err := c.Get(ctx, key)
		require.NoError(t, err)
		require.True(t, exists)
		require.Equal(t, []byte(payload), decodeString(t, got))

		return got
	}

	t.Run("The object which does not exist is saved", func(t *testing.T) {
		created, err := c.Create(ctx, "key", object("key", "first"))
		require.NoError(t, err)
		require.True(t, created)

		requireObject("key", "first")
	})

	t.Run("The existing object is not changed", func(t *testing.T) {
		rev := requireObject("key", "first").GetRev()

		created, err := c.Create(ctx, "key", object("key", "second"))
		require.NoError(t, err)
		require.False(t, created)

		require.Equal(t, rev, requireObject("key", "first").GetRev())
	})

	t.Run("The key of the object is checked", func(t *testing.T) {
		created, err := c.Create(ctx, "other", object("key", "value"))
		require.Error(t, err)
		require.False(t, created)
	})

	t.Run("The object which was read before it was removed is not returned after it is created again", func(t *testing.T) {
		// The object with the TTL is kept by the cache
		old := object("cached", "old")
		old.Meta.Expires = util.NewType(meta.NewTime(time.Now().Add(time.Hour)))
		old.TTL = old.Meta.Expires

		require.NoError(t, c.Put(ctx, "cached", old))

		_, exists, err := c.Get(ctx, "cached")
		require.NoError(t, err)
		require.True(t, exists)

		// Removed by another instance
		removed, err := cache.NewRemoteCache[*Object](collection).Remove(ctx, "cached")
		require.NoError(t, err)
		require.True(t, removed)

		got, exists, err := c.Get(ctx, "cached")
		require.NoError(t, err)
		require.True(t, exists)
		require.Equal(t, []byte("old"), decodeString(t, got))

		created, err := c.Create(ctx, "cached", object("cached", "new"))
		require.NoError(t, err)
		require.True(t, created)

		got, exists, err = c.Get(ctx, "cached")
		require.NoError(t, err)
		require.True(t, exists)
		require.Equal(t, []byte("new"), decodeString(t, got))
	})

	t.Run("The special characters in the key", func(t *testing.T) {
		for _, key := range []string{"a.b", "a:b", "a@b", "a_b-c"} {
			created, err := c.Create(ctx, key, object(key, "first"))
			require.NoError(t, err, key)
			require.True(t, created, key)

			created, err = c.Create(ctx, key, object(key, "second"))
			require.NoError(t, err, key)
			require.False(t, created, key)

			requireObject(key, "first")
		}
	})

	t.Run("Only one of the concurrent calls creates the object", func(t *testing.T) {
		const calls = 32

		results := make([]bool, calls)
		errs := make([]error, calls)

		var wg sync.WaitGroup

		for id := range results {
			wg.Add(1)

			go func() {
				defer wg.Done()

				results[id], errs[id] = c.Create(ctx, "concurrent", object("concurrent", "value"))
			}()
		}

		wg.Wait()

		created := 0

		for id := range results {
			require.NoError(t, errs[id])

			if results[id] {
				created++
			}
		}

		require.Equal(t, 1, created)
	})
}
