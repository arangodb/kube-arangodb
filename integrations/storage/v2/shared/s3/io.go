//
// DISCLAIMER
//
// Copyright 2024-2026 ArangoDB GmbH, Cologne, Germany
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

package s3

import (
	"context"
	"path"
	goStrings "strings"

	"github.com/aws/aws-sdk-go/service/s3"
	"github.com/aws/aws-sdk-go/service/s3/s3iface"
	"github.com/aws/aws-sdk-go/service/s3/s3manager"

	pbImplStorageV2Shared "github.com/arangodb/kube-arangodb/integrations/storage/v2/shared"
	"github.com/arangodb/kube-arangodb/pkg/util"
)

type ios struct {
	config     Configuration
	client     s3iface.S3API
	uploader   *s3manager.Uploader
	downloader *s3manager.Downloader
}

func (i *ios) key(keys ...string) string {
	out := path.Join(goStrings.TrimPrefix(i.config.BucketPrefix, "/"), path.Join(keys...))

	if len(keys) > 0 {
		if goStrings.HasSuffix(keys[len(keys)-1], "/") {
			out = out + "/"
		}
	}

	return out
}

func (i *ios) clean(key string) string {
	return goStrings.TrimPrefix(goStrings.TrimPrefix(key, i.key()), "/")
}

func (i *ios) Write(ctx context.Context, key string) (pbImplStorageV2Shared.Writer, error) {
	w := newWriter(i)

	w.start(ctx, i.uploadInput(ctx, key))

	return w, nil
}

// uploadInput builds the S3 upload request for key, recording the authenticated caller (when present) as
// object user-metadata (x-amz-meta-arangodb-user) so a written object carries a durable mark of which
// internal user created it.
func (i *ios) uploadInput(ctx context.Context, key string) *s3manager.UploadInput {
	input := &s3manager.UploadInput{
		Bucket: util.NewType(i.config.BucketName),
		Key:    util.NewType(i.key(key)),
	}

	if user, ok := callerIdentity(ctx); ok {
		input.Metadata = map[string]*string{
			callerMetadataKey: util.NewType(user),
		}
	}

	return input
}

func (i *ios) Read(ctx context.Context, key string) (pbImplStorageV2Shared.Reader, error) {
	r := newReader(i)

	r.start(ctx, &s3.GetObjectInput{
		Bucket: util.NewType(i.config.BucketName),
		Key:    util.NewType(i.key(key)),
	})

	return r, nil
}
