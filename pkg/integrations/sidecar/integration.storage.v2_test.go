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

package sidecar

import (
	"testing"

	"github.com/stretchr/testify/require"

	platformApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1beta1"
	sharedApi "github.com/arangodb/kube-arangodb/pkg/apis/shared/v1"
	"github.com/arangodb/kube-arangodb/pkg/util"
)

func s3StorageWithCredentials(secretName string) *platformApi.ArangoPlatformStorage {
	return &platformApi.ArangoPlatformStorage{
		Spec: platformApi.ArangoPlatformStorageSpec{
			Backend: &platformApi.ArangoPlatformStorageSpecBackend{
				S3: &platformApi.ArangoPlatformStorageSpecBackendS3{
					Endpoint:          util.NewType("https://s3.example.com"),
					BucketName:        util.NewType("bucket"),
					CredentialsSecret: &sharedApi.Object{Name: secretName},
				},
			},
		},
	}
}

// Test_IntegrationStorageV2_Volumes_EnvAuth verifies the Secret-driven env-auth decision at the mount
// level: static-key auth mounts the credentials Secret, while env auth (AWS_ENV_AUTH in the Secret,
// resolved by the operator into IntegrationStorageV2.EnvAuth) mounts nothing.
func Test_IntegrationStorageV2_Volumes_EnvAuth(t *testing.T) {
	t.Run("Static auth mounts the credentials secret", func(t *testing.T) {
		i := IntegrationStorageV2{Storage: s3StorageWithCredentials("creds"), EnvAuth: false}

		volumes, mounts, err := i.Volumes()
		require.NoError(t, err)
		require.Len(t, volumes, 1)
		require.Len(t, mounts, 1)
		require.Equal(t, mountNameStorageCredentials, mounts[0].Name)
		require.Equal(t, mountPathStorageCredentials, mounts[0].MountPath)
	})

	t.Run("Env auth mounts no credentials secret", func(t *testing.T) {
		i := IntegrationStorageV2{Storage: s3StorageWithCredentials("creds"), EnvAuth: true}

		volumes, mounts, err := i.Volumes()
		require.NoError(t, err)
		require.Empty(t, volumes)
		require.Empty(t, mounts)
	})
}
