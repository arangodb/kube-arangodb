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
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	metaCache "github.com/arangodb/kube-arangodb/integrations/meta/v1/cache"
	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	"github.com/arangodb/kube-arangodb/integrations/meta/v1/encryption"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	tcache "github.com/arangodb/kube-arangodb/pkg/util/tests/cache"
	"github.com/arangodb/kube-arangodb/pkg/util/tests/tgrpc"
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
				tgrpc.AsGRPCError(t, err).Code(t, codes.InvalidArgument)
				require.ErrorContains(t, err, "is not allowed")

				_, exists, err := store.Get(t.Context(), NewConfiguration().Key("invalid"))
				require.NoError(t, err)
				require.False(t, exists)
			})
		})
	}
}

// failingDecrypt is the Base which encrypts, and fails to decrypt with the error
type failingDecrypt struct {
	encryption.Base

	err error
}

func (f *failingDecrypt) Decrypt(ctx context.Context, in *pbMetaV1.EncryptedStoreObjectEncryption) ([]byte, error) {
	if f.err != nil {
		return nil, f.err
	}

	return f.Base.Decrypt(ctx, in)
}

// Test_Service_EncryptionAtRest_Wiring checks that the service encrypts with a cache which does not, as the one of New
func Test_Service_EncryptionAtRest_Wiring(t *testing.T) {
	store := tcache.NewRemoteCache[*Object]()

	client := Client(t, store, t.Context())

	encrypted, err := anypb.New(&pbMetaV1.EncryptedStoreObject{})
	require.NoError(t, err)

	// Only the cache which encrypts refuses the object
	_, err = client.Set(t.Context(), &pbMetaV1.SetRequest{Key: "invalid", Object: encrypted})
	tgrpc.AsGRPCError(t, err).Code(t, codes.InvalidArgument)

	// The encryption is disabled by default
	object, err := anypb.New(wrapperspb.String("value"))
	require.NoError(t, err)

	_, err = client.Set(t.Context(), &pbMetaV1.SetRequest{Key: "key", Object: object})
	require.NoError(t, err)

	stored, exists, err := store.Get(t.Context(), NewConfiguration().Key("key"))
	require.NoError(t, err)
	require.True(t, exists)
	require.True(t, stored.Object.Object.MessageIs(&wrapperspb.StringValue{}))
}

// Test_Service_EncryptionAtRest_Errors checks what the clients get if an object can not be encrypted or decrypted
func Test_Service_EncryptionAtRest_Errors(t *testing.T) {
	const detail = "arn:aws:kms:eu-central-1:111122223333:key/secret-detail is not authorized"

	token, err := encryption.NewToken("token")
	require.NoError(t, err)

	other, err := encryption.NewToken("other")
	require.NoError(t, err)

	object, err := anypb.New(wrapperspb.String("value"))
	require.NoError(t, err)

	base := &failingDecrypt{Base: encryption.NewSet(token)}

	store := tcache.NewRemoteCache[*Object]()
	c := metaCache.NewEncryptedRemoteCache(store, base)

	client := Client(t, c, t.Context())

	exists := func(t *testing.T, key string) bool {
		_, exists, err := store.Get(t.Context(), NewConfiguration().Key(key))
		require.NoError(t, err)
		return exists
	}

	_, err = client.Set(t.Context(), &pbMetaV1.SetRequest{Key: "key", Object: object, Ttl: durationpb.New(time.Hour)})
	require.NoError(t, err)

	t.Run("The time to live is saved with the encrypted object", func(t *testing.T) {
		stored, _, err := store.Get(t.Context(), NewConfiguration().Key("key"))
		require.NoError(t, err)
		require.True(t, stored.Object.Object.MessageIs(&pbMetaV1.EncryptedStoreObject{}))
		require.NotNil(t, stored.TTL)
		require.False(t, stored.Expires().IsZero())
	})

	t.Run("The reason is not returned to the client", func(t *testing.T) {
		base.err = errors.Errorf("%s", detail)
		defer func() { base.err = nil }()

		_, err := client.Get(t.Context(), &pbMetaV1.ObjectRequest{Key: "key"})
		tgrpc.AsGRPCError(t, err).Code(t, codes.Internal)
		require.NotContains(t, err.Error(), "secret-detail")
		require.NotContains(t, err.Error(), "arn:aws")
	})

	t.Run("Encryption which is not available", func(t *testing.T) {
		base.err = errors.Wrapf(context.DeadlineExceeded, "%s", detail)
		defer func() { base.err = nil }()

		_, err := client.Get(t.Context(), &pbMetaV1.ObjectRequest{Key: "key"})
		tgrpc.AsGRPCError(t, err).Code(t, codes.Unavailable)
		require.NotContains(t, err.Error(), "secret-detail")
	})

	t.Run("Set does not fail once the object is saved", func(t *testing.T) {
		base.err = errors.Errorf("%s", detail)
		defer func() { base.err = nil }()

		resp, err := client.Set(t.Context(), &pbMetaV1.SetRequest{Key: "saved", Object: object})
		require.NoError(t, err)
		require.Equal(t, NewConfiguration().Key("saved"), resp.GetKey())

		var v wrapperspb.StringValue
		require.NoError(t, resp.GetObject().UnmarshalTo(&v))
		require.Equal(t, "value", v.GetValue())

		require.True(t, exists(t, "saved"))
	})

	t.Run("An object which can not be read is not moved", func(t *testing.T) {
		base.err = errors.Errorf("%s", detail)
		defer func() { base.err = nil }()

		_, err := client.Move(t.Context(), &pbMetaV1.MoveRequest{Source: "key", Destination: "moved"})
		tgrpc.AsGRPCError(t, err).Code(t, codes.Internal)
		require.NotContains(t, err.Error(), "secret-detail")

		require.True(t, exists(t, "key"))
		require.False(t, exists(t, "moved"))
	})

	t.Run("No matching encryption", func(t *testing.T) {
		c.SetEncryption(encryption.NewSet(other))
		defer c.SetEncryption(base)

		_, err := client.Get(t.Context(), &pbMetaV1.ObjectRequest{Key: "key"})
		tgrpc.AsGRPCError(t, err).Code(t, codes.FailedPrecondition)

		_, err = client.GetBatch(t.Context(), &pbMetaV1.ObjectBatchRequest{Items: []*pbMetaV1.ObjectRequest{{Key: "key"}}})
		require.Error(t, err)
	})

	t.Run("Encryption without a key does not save the object as it is", func(t *testing.T) {
		c.SetEncryption(encryption.NewSet())
		defer c.SetEncryption(base)

		_, err := client.Set(t.Context(), &pbMetaV1.SetRequest{Key: "plain", Object: object})
		tgrpc.AsGRPCError(t, err).Code(t, codes.FailedPrecondition)

		require.False(t, exists(t, "plain"))
	})

	t.Run("Object which is not encrypted, while the encryption is required", func(t *testing.T) {
		require.NoError(t, store.Put(t.Context(), NewConfiguration().Key("plain"), &Object{
			Key:    NewConfiguration().Key("plain"),
			Object: ObjectProto{Object: object},
		}))

		_, err := client.Get(t.Context(), &pbMetaV1.ObjectRequest{Key: "plain"})
		require.NoError(t, err)

		c.SetRequired(true)
		defer c.SetRequired(false)

		_, err = client.Get(t.Context(), &pbMetaV1.ObjectRequest{Key: "plain"})
		tgrpc.AsGRPCError(t, err).Code(t, codes.FailedPrecondition)
	})

	t.Run("Moved object is returned", func(t *testing.T) {
		resp, err := client.Move(t.Context(), &pbMetaV1.MoveRequest{Source: "key", Destination: "moved"})
		require.NoError(t, err)

		var v wrapperspb.StringValue
		require.NoError(t, resp.GetObject().UnmarshalTo(&v))
		require.Equal(t, "value", v.GetValue())
	})
}
