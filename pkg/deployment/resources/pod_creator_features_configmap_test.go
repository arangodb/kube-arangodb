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

	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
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
// sidecar that does not already reference it, that the arangod server container is skipped (it self-manages
// it, and the image-discovery pod's server must stay without it), and that a sidecar's own envFrom is kept.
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
				{Name: shared.ServerContainerName},
				{Name: "sidecar-plain"},
				{Name: "sidecar-user", EnvFrom: []core.EnvFromSource{userSrc}},
				{Name: "sidecar-has-cm", EnvFrom: []core.EnvFromSource{featureSrc}},
			},
		},
	}

	mountFeaturesConfigMap(p)

	// server container is skipped: it self-manages the feature ConfigMap (and the image-discovery server
	// must stay without it).
	require.Equal(t, 0, countEnvFromConfigMap(p.Spec.Containers[0], cm), "server container must be skipped")

	// plain sidecar gains it.
	require.Equal(t, 1, countEnvFromConfigMap(p.Spec.Containers[1], cm), "plain sidecar must gain the feature ConfigMap")

	// user sidecar keeps its own ConfigMap and gains the feature ConfigMap.
	require.Equal(t, 1, countEnvFromConfigMap(p.Spec.Containers[2], "user-cm"), "user ConfigMap must be kept")
	require.Equal(t, 1, countEnvFromConfigMap(p.Spec.Containers[2], cm), "user sidecar must gain the feature ConfigMap")

	// sidecar that already referenced it: must not be duplicated.
	require.Equal(t, 1, countEnvFromConfigMap(p.Spec.Containers[3], cm), "existing feature ConfigMap must not be duplicated")

	// The source added by mountFeaturesConfigMap must be optional (the ConfigMap may not exist yet).
	for _, c := range p.Spec.Containers[1:3] {
		for _, e := range c.EnvFrom {
			if e.ConfigMapRef != nil && e.ConfigMapRef.Name == cm {
				require.NotNil(t, e.ConfigMapRef.Optional, "feature ConfigMap envFrom must be optional")
				require.True(t, *e.ConfigMapRef.Optional, "feature ConfigMap envFrom must be optional")
			}
		}
	}
}

// Test_mountFeaturesConfigMap_NativeSidecars verifies the feature ConfigMap is added only to native sidecars
// (init containers with the Always restart policy), not to plain init containers, and is not duplicated.
func Test_mountFeaturesConfigMap_NativeSidecars(t *testing.T) {
	cm := features.ConfigMapName()
	always := core.ContainerRestartPolicyAlways
	never := core.ContainerRestartPolicyNever

	p := &core.PodTemplateSpec{
		Spec: core.PodSpec{
			InitContainers: []core.Container{
				{Name: "plain-init"},
				{Name: "never-init", RestartPolicy: &never},
				{Name: "native-sidecar", RestartPolicy: &always},
				{Name: "native-has-cm", RestartPolicy: &always, EnvFrom: []core.EnvFromSource{{ConfigMapRef: &core.ConfigMapEnvSource{LocalObjectReference: core.LocalObjectReference{Name: cm}}}}},
			},
		},
	}

	mountFeaturesConfigMap(p)

	require.Equal(t, 0, countEnvFromConfigMap(p.Spec.InitContainers[0], cm), "plain init container must not gain the feature ConfigMap")
	require.Equal(t, 0, countEnvFromConfigMap(p.Spec.InitContainers[1], cm), "non-Always init container must not gain the feature ConfigMap")
	require.Equal(t, 1, countEnvFromConfigMap(p.Spec.InitContainers[2], cm), "native sidecar must gain the feature ConfigMap")
	require.Equal(t, 1, countEnvFromConfigMap(p.Spec.InitContainers[3], cm), "native sidecar feature ConfigMap must not be duplicated")
}

// Test_isNativeSidecar verifies native sidecar detection (init container with the Always restart policy).
func Test_isNativeSidecar(t *testing.T) {
	always := core.ContainerRestartPolicyAlways
	never := core.ContainerRestartPolicyNever

	require.False(t, isNativeSidecar(&core.Container{Name: "x"}))
	require.False(t, isNativeSidecar(&core.Container{Name: "x", RestartPolicy: &never}))
	require.True(t, isNativeSidecar(&core.Container{Name: "x", RestartPolicy: &always}))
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
