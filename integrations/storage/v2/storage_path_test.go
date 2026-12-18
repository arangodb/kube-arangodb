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

package v2

import (
	"context"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	pbStorageV2 "github.com/arangodb/kube-arangodb/integrations/storage/v2/definition"
	pbImplStorageV2Shared "github.com/arangodb/kube-arangodb/integrations/storage/v2/shared"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
)

var errRecordingBackend = errors.Errorf("recording backend")

// recordingIO records the object keys that reach the storage backend and fails every operation, so a test
// can tell a request that was rejected up front from one that was handed to the backend.
type recordingIO struct {
	mu   sync.Mutex
	keys []string
}

func (r *recordingIO) record(key string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.keys = append(r.keys, key)
}

func (r *recordingIO) reached() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.keys...)
}

func (r *recordingIO) Init(context.Context, *pbImplStorageV2Shared.InitOptions) error { return nil }

func (r *recordingIO) Write(_ context.Context, key string) (pbImplStorageV2Shared.Writer, error) {
	r.record(key)
	return nil, errRecordingBackend
}

func (r *recordingIO) Read(_ context.Context, key string) (pbImplStorageV2Shared.Reader, error) {
	r.record(key)
	return nil, errRecordingBackend
}

func (r *recordingIO) Head(_ context.Context, key string) (*pbImplStorageV2Shared.Info, error) {
	r.record(key)
	return nil, errRecordingBackend
}

func (r *recordingIO) Delete(_ context.Context, key string) (bool, error) {
	r.record(key)
	return false, errRecordingBackend
}

func (r *recordingIO) List(_ context.Context, key string) (util.NextIterator[[]pbImplStorageV2Shared.File], error) {
	r.record(key)
	return nil, errRecordingBackend
}

// storageCalls runs every path-taking storage method against the implementation for the given path.
func storageCalls(i *implementation, p string) map[string]func() error {
	ctx := context.Background()

	return map[string]func() error{
		"WriteObject": func() error {
			return i.WriteObject(&fakeWriteServer{ctx: ctx, first: &pbStorageV2.StorageV2WriteObjectRequest{Path: path(p)}})
		},
		"ReadObject": func() error {
			return i.ReadObject(&pbStorageV2.StorageV2ReadObjectRequest{Path: path(p)}, fakeReadServer{ctx: ctx})
		},
		"HeadObject": func() error {
			_, err := i.HeadObject(ctx, &pbStorageV2.StorageV2HeadObjectRequest{Path: path(p)})
			return err
		},
		"DeleteObject": func() error {
			_, err := i.DeleteObject(ctx, &pbStorageV2.StorageV2DeleteObjectRequest{Path: path(p)})
			return err
		},
		"ListObjects": func() error {
			return i.ListObjects(&pbStorageV2.StorageV2ListObjectsRequest{Path: path(p)}, fakeListServer{ctx: ctx})
		},
	}
}

// Test_storage_PathTraversal verifies that no storage method hands the backend a path with a parent or
// current directory element. The backends join the path with the bucket prefix and clean the result, so
// such a path would address an object outside the prefix the caller was authorized for, or outside the
// deployment's bucket prefix.
func Test_storage_PathTraversal(t *testing.T) {
	for _, p := range []string{
		"..",
		"../other-deployment/object",
		"allowed/../denied/object",
		"allowed/..",
		"/allowed/../../object",
		"allowed/object/../../../escape",
		".",
		"./denied/object",
		"allowed/./object",
	} {
		t.Run(p, func(t *testing.T) {
			for name := range storageCalls(&implementation{io: &recordingIO{}}, p) {
				t.Run(name, func(t *testing.T) {
					backend := &recordingIO{}

					err := storageCalls(&implementation{io: backend}, p)[name]()
					require.Error(t, err)
					require.Equal(t, codes.InvalidArgument, status.Code(err), "got: %v", err)
					require.Empty(t, backend.reached(), "the path must not reach the storage backend")
				})
			}
		})
	}
}

// Test_storage_PathAccepted verifies that ordinary paths - including names that merely contain dots - are
// still handed to the backend unchanged.
func Test_storage_PathAccepted(t *testing.T) {
	for _, p := range []string{
		"object",
		"dir/object",
		"/dir/object",
		"dir/sub/",
		"dir/object.tar.gz",
		"dir/.hidden",
		"dir/..hidden",
		"dir/a..b",
		"dir/...",
	} {
		t.Run(p, func(t *testing.T) {
			for name := range storageCalls(&implementation{io: &recordingIO{}}, p) {
				t.Run(name, func(t *testing.T) {
					backend := &recordingIO{}

					err := storageCalls(&implementation{io: backend}, p)[name]()
					require.ErrorIs(t, err, errRecordingBackend)
					require.Equal(t, []string{p}, backend.reached())
				})
			}
		})
	}
}

func Test_validatePath(t *testing.T) {
	require.NoError(t, validatePath(""))
	require.NoError(t, validatePath("a/b"))
	require.NoError(t, validatePath("a//b"))

	for _, p := range []string{"..", "a/..", "../a", "a/../b", ".", "a/./b"} {
		require.Equal(t, codes.InvalidArgument, status.Code(validatePath(p)), p)
	}
}
