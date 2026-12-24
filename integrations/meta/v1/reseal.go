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
	"net/url"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	adbDriverV2 "github.com/arangodb/go-driver/v2/arangodb"
	adbDriverV2Shared "github.com/arangodb/go-driver/v2/arangodb/shared"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

// KeyIDs returns the document keys of the objects with a secret by the id of their platform key. The id is empty for the
// old format.
func KeyIDs(ctx context.Context, col adbDriverV2.Collection) (map[string][]string, error) {
	// The value starts with the id. 344 characters are enough for the longest name that an entry of a Secret can have.
	cursor, err := col.Database().Query(ctx, "FOR d IN @@c LET o = d.object.Object FILTER o.type_url IN @types RETURN {key: d._key, object: {type_url: o.type_url, value: LEFT(o.value, 344)}}", &adbDriverV2.QueryOptions{
		BindVars: map[string]interface{}{
			"@c":    col.Name(),
			"types": []string{typeURL(&pbMetaV1.EncryptedObject{}), typeURL(&pbMetaV1.SealedObject{})},
		},
	})
	if err != nil {
		return nil, err
	}
	defer cursor.Close()

	ids := map[string][]string{}

	for cursor.HasMore() {
		var d struct {
			Key    string     `json:"key"`
			Object *anypb.Any `json:"object"`
		}
		if _, err := cursor.ReadDocument(ctx, &d); err != nil {
			return nil, err
		}

		id := keyID(d.Object)
		ids[id] = append(ids[id], d.Key)
	}

	return ids, nil
}

func typeURL(m proto.Message) string {
	return "type.googleapis.com/" + string(m.ProtoReflect().Descriptor().FullName())
}

// keyID also reads an object that is cut off after the id.
func keyID(in *anypb.Any) string {
	if !IsSealed(in) {
		return ""
	}

	if field, _, n := protowire.ConsumeTag(in.GetValue()); field == 1 {
		if id, n := protowire.ConsumeString(in.GetValue()[n:]); n > 0 {
			return id
		}
	}

	// The object is damaged. No Secret can have an entry with this name.
	return "?"
}

// Reseal moves these documents under the active key, or back to the old format while there is none. It does not look into
// the inner object.
func Reseal(ctx context.Context, col adbDriverV2.Collection, keys SealKeys, documents []string) (int, error) {
	var changed int
	var failed []error

	for _, key := range documents {
		n, err := resealOne(ctx, col, keys, key)
		if err != nil && len(failed) < 10 {
			// One object that cannot be opened must not keep the others from being sealed.
			failed = append(failed, errors.WithMessagef(err, "Unable to seal %s", key))
		}

		changed += n
	}

	return changed, errors.Errors(failed...)
}

func resealOne(ctx context.Context, col adbDriverV2.Collection, keys SealKeys, key string) (int, error) {
	for {
		var o Object
		if _, err := col.ReadDocument(ctx, url.QueryEscape(key), &o); err != nil {
			if adbDriverV2Shared.IsNotFound(err) {
				return 0, nil
			}

			return 0, err
		}

		if id := keyID(o.Object.Object); id == keys.Active || (id == "" && !pbMetaV1.IsEncryptedObject(o.Object.Object)) {
			return 0, nil
		}

		open, err := keys.Open(key, o.Object.Object)
		if err != nil {
			return 0, err
		}

		sealed, err := keys.Seal(key, open)
		if err != nil {
			return 0, err
		}

		_, err = col.UpdateDocumentWithOptions(ctx, url.QueryEscape(key), map[string]interface{}{
			"_rev":   o.GetRev(),
			"object": ObjectProto{Object: sealed},
		}, &adbDriverV2.CollectionDocumentUpdateOptions{IgnoreRevs: util.NewType(false)})
		if err == nil {
			return 1, nil
		}

		if adbDriverV2Shared.IsNotFound(err) {
			return 0, nil
		}

		// Somebody wrote in between, take the new revision.
		if !adbDriverV2Shared.IsPreconditionFailed(err) && !adbDriverV2Shared.IsConflict(err) {
			return 0, err
		}
	}
}
