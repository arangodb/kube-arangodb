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
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/wrapperspb"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	tcache "github.com/arangodb/kube-arangodb/pkg/util/tests/cache"
)

func Test_Seal(t *testing.T) {
	ctx := t.Context()
	store := tcache.NewRemoteCache[*Object]()
	dir := t.TempDir()
	client := Client(t, store, ctx, func(c Configuration) Configuration {
		c.Seal = func() (SealKeys, error) { return LoadSealKeys(dir) }
		return c
	})
	secret := &pbMetaV1.ObjectSecret{Secret: &pbMetaV1.ObjectSecret_Token{Token: &pbMetaV1.ObjectSecretToken{Token: "P@ssw0rd"}}}

	file := func(name string, data []byte) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), data, 0o600))
	}
	set := func(key, value string, s *pbMetaV1.ObjectSecret) error {
		_, err := client.Set(ctx, &pbMetaV1.SetRequest{Key: key, Object: mustAny(t, value), Secret: s})
		return err
	}
	get := func(key string, s *pbMetaV1.ObjectSecret) (string, error) {
		resp, err := client.Get(ctx, &pbMetaV1.ObjectRequest{Key: key, Secret: s})
		if err != nil {
			return "", err
		}
		var v wrapperspb.StringValue
		require.NoError(t, resp.GetObject().UnmarshalTo(&v))
		return v.GetValue(), nil
	}
	requireGet := func(key, value string, s *pbMetaV1.ObjectSecret) {
		t.Helper()
		v, err := get(key, s)
		require.NoError(t, err)
		require.Equal(t, value, v)
	}
	storedType := func(key string) string {
		o, _, err := store.Get(ctx, key)
		require.NoError(t, err)
		return o.Object.Object.GetTypeUrl()
	}

	const (
		encrypted = "type.googleapis.com/v1.EncryptedObject"
		sealed    = "type.googleapis.com/v1.SealedObject"
	)

	// Not switched on yet
	file("k1", bytes.Repeat([]byte{1}, 32))
	file(SealActive, nil)
	require.NoError(t, set("before", "1", secret))
	require.Equal(t, encrypted, storedType("before"))

	// Switched on
	file(SealActive, []byte("k1\n"))
	requireGet("before", "1", secret)
	require.NoError(t, set("after", "2", secret))
	require.Equal(t, sealed, storedType("after"))
	requireGet("after", "2", secret)
	require.NoError(t, set("plain", "3", nil))
	require.Equal(t, "type.googleapis.com/google.protobuf.StringValue", storedType("plain"))

	// Nothing works without the secret
	missing := "rpc error: code = FailedPrecondition desc = Decryption failed: Object encrypted, but secret is missing"
	_, err := get("after", nil)
	require.EqualError(t, err, missing)
	_, err = client.Set(ctx, &pbMetaV1.SetRequest{Key: "after"})
	require.EqualError(t, err, missing)
	_, err = client.Delete(ctx, &pbMetaV1.ObjectRequest{Key: "after"})
	require.EqualError(t, err, missing)
	_, err = client.Move(ctx, &pbMetaV1.MoveRequest{Source: "after", Destination: "moved"})
	require.EqualError(t, err, missing)

	o, _, err := store.Get(ctx, "after")
	require.NoError(t, err)
	_, err = client.Set(ctx, &pbMetaV1.SetRequest{Key: "copy", Object: o.Object.Object})
	require.EqualError(t, err, "rpc error: code = InvalidArgument desc = Object is already sealed")

	// A copy in the database doesn't open under another key
	o.Key = "copy"
	require.NoError(t, store.Put(ctx, "copy", o))
	_, err = get("copy", secret)
	require.EqualError(t, err, "rpc error: code = FailedPrecondition desc = Unsealing failed: cipher: message authentication failed")

	// The active entry is gone: no way back to the old format, everything stored can still be read
	require.NoError(t, os.Remove(filepath.Join(dir, SealActive)))
	require.EqualError(t, set("after", "4", secret), "rpc error: code = FailedPrecondition desc = Sealing failed: No active platform key")
	requireGet("after", "2", secret)

	// The key is gone
	require.NoError(t, os.RemoveAll(dir))
	_, err = get("after", secret)
	require.ErrorContains(t, err, "no such file or directory")
	requireGet("before", "1", secret)
	require.NoError(t, set("plain", "5", nil))
	requireGet("plain", "5", nil)
}

// Test_LoadSealKeys_Update reads the folder while the kubelet replaces the Secret: ..data is switched, the links next to it are not.
func Test_LoadSealKeys_Update(t *testing.T) {
	dir := t.TempDir()
	version := func(name string, files map[string]string) {
		require.NoError(t, os.Mkdir(filepath.Join(dir, name), 0o700))
		for k, v := range files {
			require.NoError(t, os.WriteFile(filepath.Join(dir, name, k), []byte(v), 0o600))
		}
	}
	version("..1", map[string]string{"k1": "first", SealActive: "k1"})
	require.NoError(t, os.Symlink("..1", filepath.Join(dir, "..data")))
	for _, k := range []string{"k1", SealActive} {
		require.NoError(t, os.Symlink(filepath.Join("..data", k), filepath.Join(dir, k)))
	}

	keys, err := LoadSealKeys(dir)
	require.NoError(t, err)
	require.Equal(t, SealKeys{Active: "k1", Keys: map[string][]byte{"k1": []byte("first")}, marker: true}, keys)

	version("..2", map[string]string{"k2": "second", SealActive: "k2"})
	require.NoError(t, os.Symlink("..2", filepath.Join(dir, "..data_tmp")))
	require.NoError(t, os.Rename(filepath.Join(dir, "..data_tmp"), filepath.Join(dir, "..data")))

	keys, err = LoadSealKeys(dir)
	require.NoError(t, err)
	require.Equal(t, SealKeys{Active: "k2", Keys: map[string][]byte{"k2": []byte("second")}, marker: true}, keys)
}
