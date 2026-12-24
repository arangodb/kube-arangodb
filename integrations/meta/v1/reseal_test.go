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
	"bytes"
	"context"
	"encoding/base64"
	goHttp "net/http"
	"net/url"
	"slices"
	goStrings "strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	adbDriverV2 "github.com/arangodb/go-driver/v2/arangodb"
	adbDriverV2Shared "github.com/arangodb/go-driver/v2/arangodb/shared"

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

// oneDocument is a collection with one document, in which somebody else writes before the first update.
type oneDocument struct {
	adbDriverV2.Collection

	stored  *Object
	other   *Object
	busy    bool // the other write is still running at the first update
	updates int
}

func (c *oneDocument) ReadDocument(_ context.Context, key string, result any) (adbDriverV2.DocumentMeta, error) {
	if c.stored == nil || key != url.QueryEscape(c.stored.Key) {
		return adbDriverV2.DocumentMeta{}, adbDriverV2Shared.ArangoError{HasError: true, Code: goHttp.StatusNotFound}
	}

	*result.(*Object) = *c.stored
	return adbDriverV2.DocumentMeta{}, nil
}

func (c *oneDocument) UpdateDocumentWithOptions(_ context.Context, key string, document any, opts *adbDriverV2.CollectionDocumentUpdateOptions) (adbDriverV2.CollectionDocumentUpdateResponse, error) {
	if c.updates++; c.updates == 1 {
		c.stored = c.other
		if c.busy {
			return adbDriverV2.CollectionDocumentUpdateResponse{}, adbDriverV2Shared.ArangoError{HasError: true, Code: goHttp.StatusConflict}
		}
	}

	doc := document.(map[string]any)
	switch rev, _ := doc["_rev"].(string); {
	case c.stored == nil || key != url.QueryEscape(c.stored.Key):
		return adbDriverV2.CollectionDocumentUpdateResponse{}, adbDriverV2Shared.ArangoError{HasError: true, Code: goHttp.StatusNotFound}
	case opts.IgnoreRevs != nil && !*opts.IgnoreRevs && rev != "" && rev != c.stored.GetRev():
		return adbDriverV2.CollectionDocumentUpdateResponse{}, adbDriverV2Shared.ArangoError{HasError: true, Code: goHttp.StatusPreconditionFailed}
	}

	c.stored = &Object{Key: c.stored.Key, Rev: util.NewType("written"), Object: doc["object"].(ObjectProto)}
	return adbDriverV2.CollectionDocumentUpdateResponse{}, nil
}

func Test_ResealOne(t *testing.T) {
	const key = "a%b"
	keys := NewSealKeys(map[string][]byte{"k1": bytes.Repeat([]byte{1}, 32), SealActive: []byte("k1")})

	object := func(rev string, o *anypb.Any) *Object {
		return &Object{Key: key, Rev: util.NewType(rev), Object: ObjectProto{Object: o}}
	}
	encrypted := func(data string) *anypb.Any {
		o, err := anypb.New(&pbMetaV1.EncryptedObject{Object: data})
		require.NoError(t, err)
		return o
	}
	first, second, plain := object("1", encrypted("first")), object("2", encrypted("second")), object("2", mustAny(t, "plain"))

	for name, c := range map[string]struct {
		stored, other    *Object
		changed, updates int
		expected         *anypb.Any
	}{
		"nobody else writes":          {first, first, 1, 1, first.Object.Object},
		"another secret in between":   {first, second, 1, 2, second.Object.Object},
		"a plain object in between":   {first, plain, 0, 1, plain.Object.Object},
		"deleted in between":          {first, nil, 0, 1, nil},
		"deleted before":              {nil, nil, 0, 0, nil},
		"plain object from the start": {plain, plain, 0, 0, plain.Object.Object},
	} {
		t.Run(name, func(t *testing.T) {
			col := &oneDocument{stored: c.stored, other: c.other}

			changed, err := resealOne(t.Context(), col, keys, key)
			require.NoError(t, err)
			require.Equal(t, []int{c.changed, c.updates}, []int{changed, col.updates})

			if c.expected == nil {
				require.Nil(t, col.stored)
				return
			}

			require.Equal(t, c.changed == 1, IsSealed(col.stored.Object.Object))
			open, err := keys.Open(key, col.stored.Object.Object)
			require.NoError(t, err)
			require.True(t, proto.Equal(c.expected, open))
		})
	}

	t.Run("two writes at the same time", func(t *testing.T) {
		col := &oneDocument{stored: first, other: second, busy: true}
		changed, err := resealOne(t.Context(), col, keys, key)
		require.NoError(t, err)
		require.Equal(t, []int{1, 2}, []int{changed, col.updates})
	})
}

func Test_Reseal_Keys(t *testing.T) {
	keys := func(active string, ids ...string) SealKeys {
		content := map[string][]byte{SealActive: []byte(active)}
		for _, id := range ids {
			content[id] = bytes.Repeat([]byte(id), 32)
		}
		return NewSealKeys(content)
	}
	inner, err := anypb.New(&pbMetaV1.EncryptedObject{Object: "data"})
	require.NoError(t, err)

	for name, c := range map[string]struct {
		before   string
		keys     SealKeys
		expected string
		changed  int
		err      string
	}{
		"old format":        {"", keys("1", "1"), "1", 1, ""},
		"next key":          {"1", keys("2", "1", "2"), "2", 1, ""},
		"same key":          {"1", keys("1", "1", "2"), "1", 0, ""},
		"back":              {"1", keys("", "1"), "", 1, ""},
		"already back":      {"", keys("", "1"), "", 0, ""},
		"key not available": {"1", keys("2", "2"), "1", 0, `Received 2 errors: Unable to seal a: Platform key "1" is not available, Unable to seal a: Platform key "1" is not available`},
	} {
		t.Run(name, func(t *testing.T) {
			before, err := keys(c.before, "1").Seal("a", inner)
			require.NoError(t, err)
			o := &Object{Key: "a", Rev: util.NewType("1"), Object: ObjectProto{Object: before}}
			col := &oneDocument{stored: o, other: o}

			changed, err := Reseal(t.Context(), col, c.keys, []string{"deleted", "a", "a"})
			if c.err == "" {
				require.NoError(t, err)
			} else {
				require.EqualError(t, err, c.err)
			}
			require.Equal(t, []int{c.changed, c.changed}, []int{changed, col.updates})
			require.Equal(t, c.expected, keyID(col.stored.Object.Object))

			open, err := keys("", "1", "2").Open("a", col.stored.Object.Object)
			require.NoError(t, err)
			require.True(t, proto.Equal(inner, open))
		})
	}
}

func Test_KeyID(t *testing.T) {
	// An entry of a Secret can have a name of 253 characters
	id := goStrings.Repeat("k", 253)
	inner, err := anypb.New(&pbMetaV1.EncryptedObject{Object: goStrings.Repeat("data", 100)})
	require.NoError(t, err)
	sealed, err := NewSealKeys(map[string][]byte{id: make([]byte, 32), SealActive: []byte(id)}).Seal("a", inner)
	require.NoError(t, err)

	// The query returns only the start of the value
	start, err := base64.StdEncoding.DecodeString(base64.StdEncoding.EncodeToString(sealed.GetValue())[:344])
	require.NoError(t, err)

	require.Equal(t, "", keyID(inner))
	require.Equal(t, id, keyID(sealed))
	require.Equal(t, id, keyID(&anypb.Any{TypeUrl: sealed.GetTypeUrl(), Value: start}))
	for _, damaged := range [][]byte{{0xff}, {0x12, 1, 'x'}} {
		require.Equal(t, "?", keyID(&anypb.Any{TypeUrl: sealed.GetTypeUrl(), Value: damaged}))
	}
}

func Test_Reseal_ArangoDB(t *testing.T) {
	ctx := t.Context()

	col, err := GetCacheObjectForKVStore(t).Get(ctx)
	require.NoError(t, err)

	// An entry of a Secret can have a name of 253 characters
	long := goStrings.Repeat("k", 253)
	content := map[string][]byte{long: bytes.Repeat([]byte{1}, 32), SealActive: []byte(long)}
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
	ids := func() map[string][]string {
		r, err := KeyIDs(ctx, col)
		require.NoError(t, err)
		for _, documents := range r {
			slices.Sort(documents)
		}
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
	require.Equal(t, map[string][]string{"": {"x", "y", "z"}, "foreign": {"lost"}}, ids())

	const unreadable = `Received 1 errors: Unable to seal lost: Platform key "foreign" is not available`
	all := []string{"x", "y", "z", "plain", "lost"}

	// One object cannot be opened, another one is deleted in between, the others are wrapped.
	changed, err := Reseal(ctx, deletingCollection{Collection: col, key: "z"}, on, all)
	require.EqualError(t, err, unreadable)
	require.Equal(t, 2, changed)
	require.Equal(t, map[string][]string{long: {"x", "y"}, "foreign": {"lost"}}, ids())
	require.True(t, IsSealed(stored("x").Object.Object))
	require.Equal(t, int64(4102444800), stored("x").TTL.Unix())
	require.Equal(t, "type.googleapis.com/google.protobuf.StringValue", stored("plain").Object.Object.GetTypeUrl())

	changed, err = Reseal(ctx, col, on, all)
	require.EqualError(t, err, unreadable)
	require.Equal(t, 0, changed)

	// With an empty active entry the old format comes back byte for byte.
	changed, err = Reseal(ctx, col, off, all)
	require.EqualError(t, err, unreadable)
	require.Equal(t, 2, changed)
	require.Equal(t, map[string][]string{"": {"x", "y"}, "foreign": {"lost"}}, ids())
	require.Equal(t, encrypted("data of x").GetValue(), stored("x").Object.Object.GetValue())
	require.Equal(t, encrypted("data of y").GetValue(), stored("y").Object.Object.GetValue())

	// A damaged object is counted and does not stop the others.
	create("damaged", &anypb.Any{TypeUrl: typeURL(&pbMetaV1.SealedObject{}), Value: []byte{0xff}})
	require.Equal(t, map[string][]string{"": {"x", "y"}, "foreign": {"lost"}, "?": {"damaged"}}, ids())
	changed, err = Reseal(ctx, col, on, []string{"damaged", "x"})
	require.ErrorContains(t, err, "Unable to seal damaged: proto:")
	require.Equal(t, 1, changed)
	require.Equal(t, map[string][]string{"": {"y"}, long: {"x"}, "foreign": {"lost"}, "?": {"damaged"}}, ids())
}
