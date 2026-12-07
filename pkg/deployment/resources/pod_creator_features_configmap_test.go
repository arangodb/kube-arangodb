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

package resources

import (
	"testing"

	"github.com/stretchr/testify/require"
	core "k8s.io/api/core/v1"

	"github.com/arangodb/kube-arangodb/pkg/deployment/features"
)

func countEnvFromConfigMap(c core.Container, name string) int {
	n := 0
	for _, e := range c.EnvFrom {
		if e.ConfigMapRef != nil && e.ConfigMapRef.Name == name {
			n++
		}
	}
	return n
}

// Test_mountFeaturesConfigMap verifies that the feature ConfigMap is added as an envFrom source to every
// container that does not already reference it, that the existing reference (arangod) is not duplicated, and
// that a sidecar's own envFrom sources are preserved.
func Test_mountFeaturesConfigMap(t *testing.T) {
	cm := features.ConfigMapName()

	featureSrc := core.EnvFromSource{
		ConfigMapRef: &core.ConfigMapEnvSource{
			LocalObjectReference: core.LocalObjectReference{Name: cm},
		},
	}
	userSrc := core.EnvFromSource{
		ConfigMapRef: &core.ConfigMapEnvSource{
			LocalObjectReference: core.LocalObjectReference{Name: "user-cm"},
		},
	}

	p := &core.PodTemplateSpec{
		Spec: core.PodSpec{
			Containers: []core.Container{
				{Name: "arangod", EnvFrom: []core.EnvFromSource{featureSrc}},
				{Name: "sidecar-plain"},
				{Name: "sidecar-user", EnvFrom: []core.EnvFromSource{userSrc}},
			},
		},
	}

	mountFeaturesConfigMap(p)

	// arangod already referenced it: must not be duplicated.
	require.Equal(t, 1, countEnvFromConfigMap(p.Spec.Containers[0], cm), "arangod feature ConfigMap must not be duplicated")

	// plain sidecar gains it.
	require.Equal(t, 1, countEnvFromConfigMap(p.Spec.Containers[1], cm), "plain sidecar must gain the feature ConfigMap")

	// user sidecar keeps its own ConfigMap and gains the feature ConfigMap.
	require.Equal(t, 1, countEnvFromConfigMap(p.Spec.Containers[2], "user-cm"), "user ConfigMap must be kept")
	require.Equal(t, 1, countEnvFromConfigMap(p.Spec.Containers[2], cm), "user sidecar must gain the feature ConfigMap")

	// The added source must be optional (the ConfigMap may not exist yet).
	for _, c := range p.Spec.Containers[1:] {
		for _, e := range c.EnvFrom {
			if e.ConfigMapRef != nil && e.ConfigMapRef.Name == cm {
				require.NotNil(t, e.ConfigMapRef.Optional, "feature ConfigMap envFrom must be optional")
				require.True(t, *e.ConfigMapRef.Optional, "feature ConfigMap envFrom must be optional")
			}
		}
	}
}

// Test_containerHasFeaturesConfigMap verifies detection of an existing feature ConfigMap envFrom reference.
func Test_containerHasFeaturesConfigMap(t *testing.T) {
	cm := features.ConfigMapName()

	require.False(t, containerHasFeaturesConfigMap(&core.Container{Name: "x"}))

	require.True(t, containerHasFeaturesConfigMap(&core.Container{
		EnvFrom: []core.EnvFromSource{{ConfigMapRef: &core.ConfigMapEnvSource{LocalObjectReference: core.LocalObjectReference{Name: cm}}}},
	}))

	require.False(t, containerHasFeaturesConfigMap(&core.Container{
		EnvFrom: []core.EnvFromSource{{ConfigMapRef: &core.ConfigMapEnvSource{LocalObjectReference: core.LocalObjectReference{Name: "other"}}}},
	}))
}
