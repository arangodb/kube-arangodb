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
	"encoding/base64"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/wrapperspb"

	pbMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1/definition"
	tcache "github.com/arangodb/kube-arangodb/pkg/util/tests/cache"
)

func Test_Seal(t *testing.T) {
	ctx := t.Context()
	store := tcache.NewRemoteCache[*Object]()
	dir := t.TempDir()
	client := Client(t, store, ctx, func(c Configuration) Configuration {
		c.Keys = dir
		return c
	})
	secret := &pbMetaV1.ObjectSecret{Secret: &pbMetaV1.ObjectSecret_Token{Token: &pbMetaV1.ObjectSecretToken{Token: "P@ssw0rd"}}}

	file := func(name string, data []byte) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), data, 0o600))
	}
	set := func(key, value string, s *pbMetaV1.ObjectSecret) error {
		resp, err := client.Set(ctx, &pbMetaV1.SetRequest{Key: key, Object: mustAny(t, value), Secret: s})
		require.False(t, IsSealed(resp.GetObject()))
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

	// The document key is part of the authenticated data
	o.Key = "copy"
	require.NoError(t, store.Put(ctx, "copy", o))
	_, err = get("copy", secret)
	require.EqualError(t, err, "rpc error: code = Unavailable desc = Unsealing failed: cipher: message authentication failed")

	// The active entry is gone: no way back to the old format, everything stored can still be read
	require.NoError(t, os.Remove(filepath.Join(dir, SealActive)))
	require.EqualError(t, set("after", "4", secret), "rpc error: code = Unavailable desc = Sealing failed: No active platform key")
	requireGet("after", "2", secret)

	// The key is gone
	require.NoError(t, os.RemoveAll(dir))
	noKeys := " failed: open " + dir + ": no such file or directory"
	_, err = get("after", secret)
	require.EqualError(t, err, "rpc error: code = Unavailable desc = Unsealing"+noKeys)
	require.EqualError(t, set("after", "4", secret), "rpc error: code = Unavailable desc = Sealing"+noKeys)
	requireGet("before", "1", secret)
	require.NoError(t, set("plain", "5", nil))
	requireGet("plain", "5", nil)
}

func Test_Seal_StaleCache(t *testing.T) {
	ctx := t.Context()
	keys := NewSealKeys(map[string][]byte{"k1": bytes.Repeat([]byte{1}, 32), "k2": bytes.Repeat([]byte{2}, 32)})
	object, err := tokenSecret().Encrypt(mustAny(t, "1"))
	require.NoError(t, err)
	sealed := func(id string) *Object {
		keys.Active = id
		o, err := keys.Seal("pre_a", object)
		require.NoError(t, err)
		return &Object{Key: "pre_a", Object: ObjectProto{Object: o}}
	}

	store := &staleCache{RemoteCache: tcache.NewRemoteCache[*Object](), stale: sealed("k1")}
	require.NoError(t, store.Put(ctx, "pre_a", sealed("k2")))

	// k1 was removed after the rotation
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "k2"), keys.Keys["k2"], 0o600))
	client := Client(t, store, ctx, func(c Configuration) Configuration {
		c.Prefix, c.Keys = "pre", dir
		return c
	})

	_, err = client.Get(ctx, &pbMetaV1.ObjectRequest{Key: "a", Secret: tokenSecret()})
	require.EqualError(t, err, `rpc error: code = Unavailable desc = Unsealing failed: Platform key "k1" is not available`)

	resp, err := client.Get(ctx, &pbMetaV1.ObjectRequest{Key: "a", Secret: tokenSecret()})
	require.NoError(t, err)
	require.True(t, proto.Equal(mustAny(t, "1"), resp.GetObject()))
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

	// A key that cannot be read must not look like a key that is not there
	require.NoError(t, os.Mkdir(filepath.Join(dir, "..2", "k3"), 0o700))
	_, err = LoadSealKeys(dir)
	require.ErrorIs(t, err, syscall.EISDIR)
}

// Test_LoadSealKeys_SwitchedWhileReading stops at a named pipe until the kubelet has switched ..data.
func Test_LoadSealKeys_SwitchedWhileReading(t *testing.T) {
	for name, deleted := range map[string]bool{"previous version is complete": false, "previous version is being deleted": true} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := func(names ...string) string { return filepath.Join(append([]string{dir}, names...)...) }

			require.NoError(t, os.Mkdir(path("..1"), 0o700))
			require.NoError(t, syscall.Mkfifo(path("..1", SealActive), 0o600))
			require.NoError(t, os.WriteFile(path("..1", "k1"), []byte("first"), 0o600))
			require.NoError(t, os.Mkdir(path("..2"), 0o700))
			require.NoError(t, os.WriteFile(path("..2", SealActive), []byte("k2"), 0o600))
			require.NoError(t, os.WriteFile(path("..2", "k2"), []byte("second"), 0o600))
			require.NoError(t, os.Symlink("..1", path("..data")))
			require.NoError(t, os.Symlink("..2", path("..data_tmp")))

			var keys SealKeys
			done := make(chan error)
			go func() {
				var err error
				keys, err = LoadSealKeys(dir)
				done <- err
			}()

			// This works as soon as the other side reads the file
			var pipe *os.File
			require.Eventually(t, func() bool {
				var err error
				pipe, err = os.OpenFile(path("..1", SealActive), os.O_WRONLY|syscall.O_NONBLOCK, 0)
				return err == nil
			}, 10*time.Second, time.Millisecond)
			require.NoError(t, os.Rename(path("..data_tmp"), path("..data")))
			if deleted {
				require.NoError(t, os.Remove(path("..1", "k1")))
			}
			_, err := pipe.WriteString("k1")
			require.NoError(t, err)
			require.NoError(t, pipe.Close())

			require.NoError(t, <-done)
			require.Equal(t, SealKeys{Active: "k2", Keys: map[string][]byte{"k2": []byte("second")}, marker: true}, keys)
		})
	}
}

// Test_Seal_Format opens an object that was stored before, so the format cannot change unnoticed.
func Test_Seal_Format(t *testing.T) {
	keys := NewSealKeys(map[string][]byte{"k1": bytes.Repeat([]byte{1}, 32), SealActive: []byte("k1")})

	data, err := base64.StdEncoding.DecodeString("CgJrMRJM9is9f1gqwmL97XqK+og/b7tGmU/WZGjlOUDthZtnPLyUcDmapwQc6z/lURZjxMHUFRS+V8ods5ZjpkqTQzVS0PfHaxhUbdTUB/nCJg==")
	require.NoError(t, err)

	open, err := keys.Open("key", &anypb.Any{TypeUrl: "type.googleapis.com/v1.SealedObject", Value: data})
	require.NoError(t, err)
	require.Equal(t, "type.googleapis.com/v1.EncryptedObject", open.GetTypeUrl())

	var o pbMetaV1.EncryptedObject
	require.NoError(t, open.UnmarshalTo(&o))
	require.Equal(t, "data", o.GetObject())
}
