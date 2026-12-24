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
	"context"
	"net/url"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	adbDriverV2 "github.com/arangodb/go-driver/v2/arangodb"
	adbDriverV2Shared "github.com/arangodb/go-driver/v2/arangodb/shared"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

func typeURL(m proto.Message) string {
	return "type.googleapis.com/" + string(m.ProtoReflect().Descriptor().FullName())
}

// Reseal moves every client-encrypted object under the active key. The Operator runs it after the gate opens and after
// a key rotation. It treats the inner object as opaque and never needs the caller's token.
// Without an active key it writes the inner objects back, which is the step before an Operator downgrade.
func Reseal(ctx context.Context, col adbDriverV2.Collection, keys SealKeys) (int, error) {
	cursor, err := col.Database().Query(ctx, "FOR d IN @@c FILTER d.object.Object.type_url IN @types RETURN d._key", &adbDriverV2.QueryOptions{
		BindVars: map[string]interface{}{
			"@c":    col.Name(),
			"types": []string{typeURL(&pbMetaV1.EncryptedObject{}), typeURL(&pbMetaV1.SealedObject{})},
		},
	})
	if err != nil {
		return 0, err
	}
	defer cursor.Close()

	var changed int
	var failed []error

	for cursor.HasMore() {
		var key string
		if _, err := cursor.ReadDocument(ctx, &key); err != nil {
			return changed, err
		}

		n, err := resealOne(ctx, col, keys, key)
		if err != nil {
			// One object that cannot be opened must not keep the others from being sealed.
			failed = append(failed, errors.WithMessagef(err, "Unable to seal %s", key))
		}

		changed += n
	}

	return changed, errors.Errors(failed...)
}

// KeyIDs counts the client-encrypted objects per platform key. Objects without the platform layer are under the empty id.
func KeyIDs(ctx context.Context, col adbDriverV2.Collection) (map[string]int, error) {
	cursor, err := col.Database().Query(ctx, "FOR d IN @@c FILTER d.object.Object.type_url IN @types RETURN d.object.Object", &adbDriverV2.QueryOptions{
		BindVars: map[string]interface{}{
			"@c":    col.Name(),
			"types": []string{typeURL(&pbMetaV1.EncryptedObject{}), typeURL(&pbMetaV1.SealedObject{})},
		},
	})
	if err != nil {
		return nil, err
	}
	defer cursor.Close()

	ids := map[string]int{}

	for cursor.HasMore() {
		var o anypb.Any
		if _, err := cursor.ReadDocument(ctx, &o); err != nil {
			return nil, err
		}

		var s pbMetaV1.SealedObject
		if IsSealed(&o) && o.UnmarshalTo(&s) != nil {
			// A damaged object must not keep the others from being sealed. No Secret can have an entry with this name.
			s.KeyId = "?"
		}

		ids[s.GetKeyId()]++
	}

	return ids, nil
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

		if IsSealed(o.Object.Object) {
			var s pbMetaV1.SealedObject
			if err := o.Object.Object.UnmarshalTo(&s); err != nil {
				return 0, err
			}

			if s.GetKeyId() == keys.Active {
				return 0, nil
			}
		} else if keys.Active == "" {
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
