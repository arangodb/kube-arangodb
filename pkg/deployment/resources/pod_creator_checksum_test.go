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
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	core "k8s.io/api/core/v1"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	"github.com/arangodb/kube-arangodb/pkg/util"
)

func checksumTestPod(initContainers ...core.Container) *core.Pod {
	return &core.Pod{
		Spec: core.PodSpec{
			Containers:     []core.Container{{Name: "server", Image: "arangodb"}},
			InitContainers: initContainers,
		},
	}
}

func checksumTestNativeSidecar(name string, args ...string) core.Container {
	return core.Container{
		Name:          name,
		Image:         "operator",
		Command:       append([]string{"/usr/bin/arangodb_operator", "sidecar"}, args...),
		RestartPolicy: util.NewType(core.ContainerRestartPolicyAlways),
	}
}

func checksumTestPodT(t *testing.T, groupSpec api.ServerGroupSpec, pod *core.Pod) string {
	checksum, err := ChecksumArangoPod(groupSpec, pod)
	require.NoError(t, err)
	return checksum
}

func Test_ChecksumArangoPod_NativeSidecars(t *testing.T) {
	ignoreMode := api.ServerGroupSpec{}
	updateMode := api.ServerGroupSpec{
		InitContainers: &api.ServerGroupInitContainers{
			Mode:       api.ServerGroupInitContainerUpdateMode.New(),
			Containers: []core.Container{{Name: "user-init", Image: "busybox"}},
		},
	}

	for name, groupSpec := range map[string]api.ServerGroupSpec{"ignore": ignoreMode, "update": updateMode} {
		t.Run(name, func(t *testing.T) {
			t.Run("Native sidecar args change the checksum", func(t *testing.T) {
				a := checksumTestPodT(t, groupSpec, checksumTestPod(checksumTestNativeSidecar("integration")))
				b := checksumTestPodT(t, groupSpec, checksumTestPod(checksumTestNativeSidecar("integration", "--storage.v2.type=s3")))
				require.NotEqual(t, a, b)
			})

			t.Run("Native sidecar image changes the checksum", func(t *testing.T) {
				c := checksumTestNativeSidecar("integration")
				a := checksumTestPodT(t, groupSpec, checksumTestPod(c))
				c.Image = "operator:new"
				b := checksumTestPodT(t, groupSpec, checksumTestPod(c))
				require.NotEqual(t, a, b)
			})

			t.Run("Reserved init containers do not change the checksum", func(t *testing.T) {
				a := checksumTestPodT(t, groupSpec, checksumTestPod(core.Container{Name: api.ServerGroupReservedInitContainerNameUUID, Image: "a"}, checksumTestNativeSidecar("integration")))
				b := checksumTestPodT(t, groupSpec, checksumTestPod(core.Container{Name: api.ServerGroupReservedInitContainerNameUUID, Image: "b"}, checksumTestNativeSidecar("integration")))
				require.Equal(t, a, b)

				r := checksumTestNativeSidecar(api.ServerGroupReservedInitContainerNameLifecycle)
				a = checksumTestPodT(t, groupSpec, checksumTestPod(r))
				r.Image = "operator:new"
				b = checksumTestPodT(t, groupSpec, checksumTestPod(r))
				require.Equal(t, a, b)
			})

			t.Run("Pod order of native sidecars is kept", func(t *testing.T) {
				a := checksumTestPodT(t, groupSpec, checksumTestPod(checksumTestNativeSidecar("exporter"), checksumTestNativeSidecar("integration")))
				b := checksumTestPodT(t, groupSpec, checksumTestPod(checksumTestNativeSidecar("integration"), checksumTestNativeSidecar("exporter")))
				require.NotEqual(t, a, b)
			})

		})
	}

	t.Run("Update mode group spec is not modified", func(t *testing.T) {
		containers := make([]core.Container, 1, 4)
		containers[0] = core.Container{Name: "user-init"}
		groupSpec := api.ServerGroupSpec{
			InitContainers: &api.ServerGroupInitContainers{
				Mode:       api.ServerGroupInitContainerUpdateMode.New(),
				Containers: containers,
			},
		}

		checksumTestPodT(t, groupSpec, checksumTestPod(checksumTestNativeSidecar("integration")))
		require.Empty(t, containers[:2][1].Name)
	})

	t.Run("Plain init containers stay out of the checksum in ignore mode", func(t *testing.T) {
		a := checksumTestPodT(t, ignoreMode, checksumTestPod(core.Container{Name: "plain", Image: "a"}))
		b := checksumTestPodT(t, ignoreMode, checksumTestPod(core.Container{Name: "plain", Image: "b"}))
		require.Equal(t, a, b)
	})

	t.Run("Checksum without native sidecars is unchanged", func(t *testing.T) {
		pod := checksumTestPod(core.Container{Name: api.ServerGroupReservedInitContainerNameUUID})

		legacy := pod.DeepCopy()
		legacy.Spec.InitContainers = nil
		data, err := json.Marshal(legacy.Spec)
		require.NoError(t, err)

		require.Equal(t, util.SHA256(data), checksumTestPodT(t, ignoreMode, pod))
	})

	t.Run("Native and regular sidecar layouts differ", func(t *testing.T) {
		c := checksumTestNativeSidecar("integration")
		native := checksumTestPodT(t, ignoreMode, checksumTestPod(c))

		regular := checksumTestPod()
		c.RestartPolicy = nil
		regular.Spec.Containers = append(regular.Spec.Containers, c)

		require.NotEqual(t, native, checksumTestPodT(t, ignoreMode, regular))
	})
}
