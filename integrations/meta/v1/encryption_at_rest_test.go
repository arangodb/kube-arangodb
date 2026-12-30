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
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	metaCache "github.com/arangodb/kube-arangodb/integrations/meta/v1/cache"
	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	"github.com/arangodb/kube-arangodb/integrations/meta/v1/encryption"
	tcache "github.com/arangodb/kube-arangodb/pkg/util/tests/cache"
)

func Test_Service_EncryptionAtRest(t *testing.T) {
	token, err := encryption.NewToken("token")
	require.NoError(t, err)

	object, err := anypb.New(wrapperspb.String("very-secret-value"))
	require.NoError(t, err)

	requireValue := func(t *testing.T, resp *pbMetaV1.ObjectResponse) {
		var v wrapperspb.StringValue
		require.NoError(t, resp.GetObject().UnmarshalTo(&v))
		require.Equal(t, "very-secret-value", v.GetValue())
	}

	for name, tc := range map[string]struct {
		encryption encryption.Base
		encrypted  bool
	}{
		"Unencrypted": {encryption: encryption.NewUnencrypted()},
		"Encrypted":   {encryption: encryption.NewSet(token), encrypted: true},
	} {
		t.Run(name, func(t *testing.T) {
			store := tcache.NewRemoteCache[*Object]()

			client := Client(t, metaCache.NewEncryptedRemoteCache(store, tc.encryption), t.Context())

			requireStored := func(t *testing.T, key string) {
				stored, exists, err := store.Get(t.Context(), NewConfiguration().Key(key))
				require.NoError(t, err)
				require.True(t, exists)
				require.Equal(t, tc.encrypted, stored.Object.Object.MessageIs(&pbMetaV1.EncryptedStoreObject{}))
			}

			t.Run("Set, Get and GetBatch", func(t *testing.T) {
				resp, err := client.Set(t.Context(), &pbMetaV1.SetRequest{Key: "key", Object: object})
				require.NoError(t, err)
				requireValue(t, resp)
				requireStored(t, "key")

				resp, err = client.Get(t.Context(), &pbMetaV1.ObjectRequest{Key: "key"})
				require.NoError(t, err)
				requireValue(t, resp)

				batch, err := client.GetBatch(t.Context(), &pbMetaV1.ObjectBatchRequest{Items: []*pbMetaV1.ObjectRequest{{Key: "key"}}})
				require.NoError(t, err)
				require.Len(t, batch.GetItems(), 1)
				requireValue(t, batch.GetItems()[0])
			})

			t.Run("Move", func(t *testing.T) {
				_, err := client.Set(t.Context(), &pbMetaV1.SetRequest{Key: "from", Object: object})
				require.NoError(t, err)

				resp, err := client.Move(t.Context(), &pbMetaV1.MoveRequest{Source: "from", Destination: "to"})
				require.NoError(t, err)
				requireValue(t, resp)
				requireStored(t, "to")
			})

			t.Run("With the secret of the request", func(t *testing.T) {
				secret := &pbMetaV1.ObjectSecret{Secret: &pbMetaV1.ObjectSecret_Token{Token: &pbMetaV1.ObjectSecretToken{Token: "client"}}}

				_, err := client.Set(t.Context(), &pbMetaV1.SetRequest{Key: "secret", Object: object, Secret: secret})
				require.NoError(t, err)
				requireStored(t, "secret")

				resp, err := client.Get(t.Context(), &pbMetaV1.ObjectRequest{Key: "secret", Secret: secret})
				require.NoError(t, err)
				requireValue(t, resp)

				// The encryption of the Meta Store does not replace the secret of the client
				_, err = client.Get(t.Context(), &pbMetaV1.ObjectRequest{Key: "secret"})
				require.ErrorContains(t, err, "Object encrypted, but secret is missing")
			})

			t.Run("Encrypted object of the client", func(t *testing.T) {
				encrypted, err := anypb.New(&pbMetaV1.EncryptedStoreObject{})
				require.NoError(t, err)

				_, err = client.Set(t.Context(), &pbMetaV1.SetRequest{Key: "invalid", Object: encrypted})
				require.ErrorContains(t, err, "is not allowed")
			})
		})
	}
}
