//
// DISCLAIMER
//
// Copyright 2024-2025 ArangoDB GmbH, Cologne, Germany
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
	core "k8s.io/api/core/v1"

	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil"
)

type IntegrationMetaV1 struct {
	Core *Core

	// KeysSecret names the Secret with the platform keys. Without it client-encrypted objects are not wrapped
	KeysSecret string
}

// MetaKeysSecretName returns the name of the Secret with the platform keys of a deployment.
func MetaKeysSecretName(deployment string) string {
	return deployment + "-meta-encryption"
}

// MetaKeysVolume mounts the platform keys. The whole Secret is mounted, so changes reach running pods.
func MetaKeysVolume(secret string) (core.Volume, core.VolumeMount) {
	return k8sutil.CreateVolumeWithSecret(shared.MetaKeysVolumeName, secret), core.VolumeMount{
		Name:      shared.MetaKeysVolumeName,
		MountPath: shared.MetaKeysVolumeMountDir,
		ReadOnly:  true,
	}
}

func (i IntegrationMetaV1) Name() []string {
	return []string{"META", "V1"}
}

func (i IntegrationMetaV1) Validate() error {
	return nil
}

func (i IntegrationMetaV1) Envs() ([]core.EnvVar, error) {
	var envs = []core.EnvVar{
		{
			Name:  "INTEGRATION_META_V1",
			Value: "true",
		},
	}

	if i.KeysSecret != "" {
		envs = append(envs, core.EnvVar{
			Name:  "INTEGRATION_META_V1_KEYS",
			Value: shared.MetaKeysVolumeMountDir,
		})
	}

	return i.Core.Envs(i, envs...), nil
}

func (i IntegrationMetaV1) GlobalEnvs() ([]core.EnvVar, error) {
	return nil, nil
}

func (i IntegrationMetaV1) Volumes() ([]core.Volume, []core.VolumeMount, error) {
	if i.KeysSecret == "" {
		return nil, nil, nil
	}

	volume, mount := MetaKeysVolume(i.KeysSecret)

	return []core.Volume{volume}, []core.VolumeMount{mount}, nil
}
