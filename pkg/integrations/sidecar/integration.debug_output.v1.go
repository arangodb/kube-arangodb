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
	core "k8s.io/api/core/v1"

	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil"
)

const (
	mountNameDebugOutput = "debug-package-mount"
)

// IntegrationDebugOutputV1 injects the debug-output integration: it mounts a shared /debug volume and enables
// the integration, which uploads /debug to the storage-v2 integration on pod shutdown (SIGTERM). It replaces
// the shutdown integration's debug extension, decoupling debug-output collection from the ordered-shutdown
// handler so it also works when native sidecars are enabled.
type IntegrationDebugOutputV1 struct {
	Core *Core
}

func (i IntegrationDebugOutputV1) Name() []string {
	return []string{"DEBUG", "OUTPUT", "V1"}
}

func (i IntegrationDebugOutputV1) Validate() error {
	return nil
}

func (i IntegrationDebugOutputV1) Envs() ([]core.EnvVar, error) {
	var envs = []core.EnvVar{
		{
			Name:  "INTEGRATION_DEBUG_OUTPUT_V1",
			Value: "true",
		},
		{
			Name:  "INTEGRATION_DEBUG_OUTPUT_V1_PATH",
			Value: "/debug",
		},
	}

	return i.Core.Envs(i, envs...), nil
}

func (i IntegrationDebugOutputV1) GlobalEnvs() ([]core.EnvVar, error) {
	return nil, nil
}

func (i IntegrationDebugOutputV1) Volumes() ([]core.Volume, []core.VolumeMount, error) {
	var volumeMounts []core.VolumeMount
	var volumes []core.Volume

	volumes = append(volumes, k8sutil.CreateVolumeEmptyDir(mountNameDebugOutput))
	volumeMounts = append(volumeMounts, core.VolumeMount{
		Name:      mountNameDebugOutput,
		MountPath: "/debug",
		ReadOnly:  true,
	})

	return volumes, volumeMounts, nil
}
