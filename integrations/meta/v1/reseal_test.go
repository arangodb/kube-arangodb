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

package v1

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/anypb"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	adbDriverV2 "github.com/arangodb/go-driver/v2/arangodb"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util"
)

// deletingCollection deletes an object after it was read and before it is written.
type deletingCollection struct {
	adbDriverV2.Collection

	key string
}

func (d deletingCollection) UpdateDocumentWithOptions(ctx context.Context, key string, document any, opts *adbDriverV2.CollectionDocumentUpdateOptions) (adbDriverV2.CollectionDocumentUpdateResponse, error) {
	if key == d.key {
		if _, err := d.Collection.DeleteDocument(ctx, key); err != nil {
			return adbDriverV2.CollectionDocumentUpdateResponse{}, err
		}
	}

	return d.Collection.UpdateDocumentWithOptions(ctx, key, document, opts)
}

func Test_Reseal_ArangoDB(t *testing.T) {
	ctx := t.Context()

	col, err := GetCacheObjectForKVStore(t).Get(ctx)
	require.NoError(t, err)

	content := map[string][]byte{"a": bytes.Repeat([]byte{1}, 32), SealActive: []byte("a")}
	on := NewSealKeys(content)
	content[SealActive] = nil
	off := NewSealKeys(content)
	foreign := NewSealKeys(map[string][]byte{"foreign": bytes.Repeat([]byte{2}, 32), SealActive: []byte("foreign")})

	encrypted := func(data string) *anypb.Any {
		o, err := anypb.New(&pbMetaV1.EncryptedObject{Object: data})
		require.NoError(t, err)
		return o
	}
	create := func(key string, o *anypb.Any) {
		_, err := col.CreateDocument(ctx, &Object{Key: key, TTL: util.NewType(meta.NewTime(time.Unix(4102444800, 0))), Object: ObjectProto{Object: o}})
		require.NoError(t, err)
	}
	stored := func(key string) *Object {
		var o Object
		_, err := col.ReadDocument(ctx, key, &o)
		require.NoError(t, err)
		return &o
	}
	ids := func() map[string]int {
		r, err := KeyIDs(ctx, col)
		require.NoError(t, err)
		return r
	}

	require.Empty(t, ids())

	for _, key := range []string{"x", "y", "z"} {
		create(key, encrypted("data of "+key))
	}
	create("plain", mustAny(t, "not a secret"))
	lost, err := foreign.Seal("lost", encrypted("data of lost"))
	require.NoError(t, err)
	create("lost", lost)
	require.Equal(t, map[string]int{"": 3, "foreign": 1}, ids())

	const unreadable = `Received 1 errors: Unable to seal lost: Platform key "foreign" is not available`

	// One object cannot be opened, another one is deleted in between, the others are wrapped.
	changed, err := Reseal(ctx, deletingCollection{Collection: col, key: "z"}, on)
	require.EqualError(t, err, unreadable)
	require.Equal(t, 2, changed)
	require.Equal(t, map[string]int{"a": 2, "foreign": 1}, ids())
	require.True(t, IsSealed(stored("x").Object.Object))
	require.Equal(t, int64(4102444800), stored("x").TTL.Unix())
	require.Equal(t, "type.googleapis.com/google.protobuf.StringValue", stored("plain").Object.Object.GetTypeUrl())

	changed, err = Reseal(ctx, col, on)
	require.EqualError(t, err, unreadable)
	require.Equal(t, 0, changed)

	// With an empty active entry the old format comes back byte for byte.
	changed, err = Reseal(ctx, col, off)
	require.EqualError(t, err, unreadable)
	require.Equal(t, 2, changed)
	require.Equal(t, map[string]int{"": 2, "foreign": 1}, ids())
	require.Equal(t, encrypted("data of x").GetValue(), stored("x").Object.Object.GetValue())
	require.Equal(t, encrypted("data of y").GetValue(), stored("y").Object.Object.GetValue())

	// A damaged object is counted and does not stop the others.
	create("damaged", &anypb.Any{TypeUrl: typeURL(&pbMetaV1.SealedObject{}), Value: []byte{0xff}})
	require.Equal(t, map[string]int{"": 2, "foreign": 1, "?": 1}, ids())
	changed, err = Reseal(ctx, col, on)
	require.ErrorContains(t, err, "Unable to seal damaged: proto:")
	require.Equal(t, 2, changed)
	require.Equal(t, map[string]int{"a": 2, "foreign": 1, "?": 1}, ids())
}
