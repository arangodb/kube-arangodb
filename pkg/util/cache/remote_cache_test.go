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
	goHttp "net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	adbDriverV2 "github.com/arangodb/go-driver/v2/arangodb"
	adbDriverV2Shared "github.com/arangodb/go-driver/v2/arangodb/shared"
)

type remoteCacheTestObject struct{ key, rev string }

func (o *remoteCacheTestObject) SetKey(key string)  { o.key = key }
func (o *remoteCacheTestObject) GetKey() string     { return o.key }
func (o *remoteCacheTestObject) GetRev() string     { return o.rev }
func (o *remoteCacheTestObject) Expires() time.Time { return time.Now().Add(time.Hour) }

type remoteCacheTestCollection struct {
	adbDriverV2.Collection

	rev   string
	write func() // runs before a write
}

func (c *remoteCacheTestCollection) ReadDocument(_ context.Context, key string, result any) (adbDriverV2.DocumentMeta, error) {
	*result.(**remoteCacheTestObject) = &remoteCacheTestObject{key: key, rev: c.rev}
	return adbDriverV2.DocumentMeta{}, nil
}

func (c *remoteCacheTestCollection) UpdateDocumentWithOptions(_ context.Context, _ string, document any, _ *adbDriverV2.CollectionDocumentUpdateOptions) (adbDriverV2.CollectionDocumentUpdateResponse, error) {
	if c.write != nil {
		c.write()
	}

	if document.(*remoteCacheTestObject).rev != c.rev {
		return adbDriverV2.CollectionDocumentUpdateResponse{}, adbDriverV2Shared.ArangoError{HasError: true, Code: goHttp.StatusPreconditionFailed}
	}

	c.rev += "+"
	return adbDriverV2.CollectionDocumentUpdateResponse{}, nil
}

func Test_RemoteCache_Put_Invalidates(t *testing.T) {
	ctx := t.Context()
	col := &remoteCacheTestCollection{rev: "1"}
	c := NewRemoteCache[*remoteCacheTestObject](Static[adbDriverV2.Collection](col))
	get := func() *remoteCacheTestObject {
		o, exists, err := c.Get(ctx, "a")
		require.NoError(t, err)
		require.True(t, exists)
		return o
	}

	cached := get()
	require.Equal(t, "1", cached.rev)

	// Somebody else writes
	col.rev = "2"
	require.Equal(t, "1", get().rev)

	require.True(t, adbDriverV2Shared.IsPreconditionFailed(c.Put(ctx, "a", cached)))
	require.Equal(t, "2", get().rev, "the caller can try again")

	// A read at the same time gets the previous version, which must not stay in the cache
	col.write = func() { get() }
	require.NoError(t, c.Put(ctx, "a", get()))
	require.Equal(t, "2+", get().rev)
}
