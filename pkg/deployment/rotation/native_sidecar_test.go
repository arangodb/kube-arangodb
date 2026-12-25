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

package rotation

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	core "k8s.io/api/core/v1"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/compare"
)

func withArgs(args ...string) podContainerBuilder {
	return func(c *core.Container) {
		c.Command = append([]string{"/usr/bin/arangodb_operator", "sidecar"}, args...)
	}
}

func withImage(image string) podContainerBuilder {
	return func(c *core.Container) {
		c.Image = image
	}
}

func Test_InitContainers_NativeSidecars(t *testing.T) {
	updateMode := api.ServerGroupSpec{
		InitContainers: &api.ServerGroupInitContainers{
			Mode: api.ServerGroupInitContainerUpdateMode.New(),
		},
	}

	for name, groupSpec := range map[string]api.ServerGroupSpec{"ignore": {}, "update": updateMode} {
		t.Run(name, func(t *testing.T) {
			runTestCases(t)(
				TestCase{
					name:      "native sidecar args change is a rotation",
					groupSpec: groupSpec,
					spec:      buildPodSpec(addContainer(shared.ServerContainerName), addInitContainer(shared.IntegrationContainerName, asNativeSidecar, withImage("operator"), withArgs("--storage.v2.type=s3"))),
					status:    buildPodSpec(addContainer(shared.ServerContainerName), addInitContainer(shared.IntegrationContainerName, asNativeSidecar, withImage("operator"), withArgs())),

					TestCaseOverride: TestCaseOverride{
						expectedMode: compare.GracefulRotation,
					},
				},
				TestCase{
					name:      "native sidecar image change is a rotation",
					groupSpec: groupSpec,
					spec:      buildPodSpec(addContainer(shared.ServerContainerName), addInitContainer(shared.IntegrationContainerName, asNativeSidecar, withImage("operator:new"))),
					status:    buildPodSpec(addContainer(shared.ServerContainerName), addInitContainer(shared.IntegrationContainerName, asNativeSidecar, withImage("operator"))),

					TestCaseOverride: TestCaseOverride{
						expectedMode: compare.GracefulRotation,
					},
				},
				TestCase{
					name:      "native sidecar added is a rotation",
					groupSpec: groupSpec,
					spec:      buildPodSpec(addContainer(shared.ServerContainerName), addInitContainer(shared.IntegrationContainerName, asNativeSidecar)),
					status:    buildPodSpec(addContainer(shared.ServerContainerName)),

					TestCaseOverride: TestCaseOverride{
						expectedMode: compare.GracefulRotation,
					},
				},
				TestCase{
					name:      "native sidecar feature ConfigMap only is a silent rotation",
					groupSpec: groupSpec,
					spec:      buildPodSpec(addContainer(shared.ServerContainerName), addInitContainer(shared.IntegrationContainerName, asNativeSidecar, withFeaturesConfigMapEnvFrom)),
					status:    buildPodSpec(addContainer(shared.ServerContainerName), addInitContainer(shared.IntegrationContainerName, asNativeSidecar)),

					TestCaseOverride: TestCaseOverride{
						expectedMode: compare.SilentRotation,
					},
				},
				TestCase{
					name:      "reserved init container change is a silent rotation",
					groupSpec: groupSpec,
					spec:      buildPodSpec(addContainer(shared.ServerContainerName), addInitContainer(api.ServerGroupReservedInitContainerNameUUID, withImage("new")), addInitContainer(shared.IntegrationContainerName, asNativeSidecar)),
					status:    buildPodSpec(addContainer(shared.ServerContainerName), addInitContainer(api.ServerGroupReservedInitContainerNameUUID, withImage("old")), addInitContainer(shared.IntegrationContainerName, asNativeSidecar)),

					TestCaseOverride: TestCaseOverride{
						expectedMode: compare.SilentRotation,
					},
				},
			)
		})
	}

	t.Run("ignore mode keeps plain init container changes silent", func(t *testing.T) {
		runTestCases(t)(TestCase{
			name:   "plain init container change",
			spec:   buildPodSpec(addContainer(shared.ServerContainerName), addInitContainer("plain", withImage("new")), addInitContainer(shared.IntegrationContainerName, asNativeSidecar)),
			status: buildPodSpec(addContainer(shared.ServerContainerName), addInitContainer("plain", withImage("old")), addInitContainer(shared.IntegrationContainerName, asNativeSidecar)),

			TestCaseOverride: TestCaseOverride{
				expectedMode: compare.SilentRotation,
			},
		})
	})
}

// Test_InitContainers_NativeSidecars_Upgrade covers templates stored by an operator which did not include native
// sidecars in the pod spec checksum: the rendered pod is unchanged, so the member must not rotate.
func Test_InitContainers_NativeSidecars_Upgrade(t *testing.T) {
	pod := buildPodSpec(addContainer(shared.ServerContainerName), addInitContainer(shared.IntegrationContainerName, asNativeSidecar, withArgs("--central=true")))

	legacy := pod.DeepCopy()
	legacy.Spec.InitContainers = nil
	data, err := json.Marshal(legacy.Spec)
	require.NoError(t, err)

	for _, g := range []api.ServerGroup{api.ServerGroupSingle, api.ServerGroupCoordinators} {
		t.Run(g.AsRole(), func(t *testing.T) {
			ds := api.DeploymentSpec{}

			spec := newTemplateFromSpec(t, pod, g, ds)

			status, err := api.GetArangoMemberPodTemplate(pod.DeepCopy(), util.SHA256(data))
			require.NoError(t, err)

			require.False(t, status.EqualPodSpecChecksum(spec.PodSpecChecksum), "pod spec checksum must change with native sidecars")
			require.True(t, status.Equals(spec), "full checksum must stay equal")

			mode, _, err := compareFunc(ds, api.MemberStatus{ID: "id"}, g, spec, status)
			require.NoError(t, err)
			require.Equal(t, compare.SkippedRotation, mode)
		})
	}
}
