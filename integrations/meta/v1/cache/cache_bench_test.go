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
	"crypto/rand"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	"github.com/arangodb/kube-arangodb/integrations/meta/v1/encryption"
	"github.com/arangodb/kube-arangodb/pkg/util/cache"
	tcache "github.com/arangodb/kube-arangodb/pkg/util/tests/cache"
)

// Benchmark_EncryptedRemoteCache compares the cache without the encryption layer (Plain) with the different encryptions. The
// objects are kept in the memory, so the results show the cost of the encryption without the database.
//
// go test --tags testing -run '^$' -bench . -benchmem ./integrations/meta/v1/cache/
func Benchmark_EncryptedRemoteCache(b *testing.B) {
	tokens := make([]encryption.Encryption, 5)
	for id := range tokens {
		token, err := encryption.NewToken(fmt.Sprintf("token-%d", id))
		require.NoError(b, err)

		tokens[id] = token
	}

	caches := []struct {
		name string
		new  func() cache.RemoteCache[*Object]
	}{
		{"Plain", tcache.NewRemoteCache[*Object]},
		{"Unencrypted", func() cache.RemoteCache[*Object] {
			return NewEncryptedRemoteCache(tcache.NewRemoteCache[*Object](), encryption.NewUnencrypted())
		}},
		{"1 Token", func() cache.RemoteCache[*Object] {
			return NewEncryptedRemoteCache(tcache.NewRemoteCache[*Object](), encryption.NewSet(tokens[:1]...))
		}},
		{"5 Tokens", func() cache.RemoteCache[*Object] {
			return NewEncryptedRemoteCache(tcache.NewRemoteCache[*Object](), encryption.NewSet(tokens...))
		}},
	}

	for _, size := range []int{128, 16 * 1024, 1024 * 1024} {
		data := make([]byte, size)
		_, err := rand.Read(data)
		require.NoError(b, err)

		content, err := anypb.New(wrapperspb.Bytes(data))
		require.NoError(b, err)

		obj := &Object{Key: "key", Object: ObjectProto{Object: content}}

		for _, c := range caches {
			b.Run(fmt.Sprintf("Put/%dB/%s", size, c.name), func(b *testing.B) {
				e := c.new()

				b.SetBytes(int64(size))
				b.ReportAllocs()

				for b.Loop() {
					if err := e.Put(b.Context(), "key", obj); err != nil {
						b.Fatal(err)
					}
				}
			})

			b.Run(fmt.Sprintf("Get/%dB/%s", size, c.name), func(b *testing.B) {
				e := c.new()
				require.NoError(b, e.Put(b.Context(), "key", obj))

				b.SetBytes(int64(size))
				b.ReportAllocs()

				for b.Loop() {
					if _, _, err := e.Get(b.Context(), "key"); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
