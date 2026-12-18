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

package v1beta1

import (
	"testing"

	"github.com/stretchr/testify/require"
	core "k8s.io/api/core/v1"

	schedulerContainerApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1/container"
	schedulerContainerResourcesApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1/container/resources"
	"github.com/arangodb/kube-arangodb/pkg/util"
)

func findRenderedContainer(cs []core.Container, name string) *core.Container {
	for i := range cs {
		if cs[i].Name == name {
			return &cs[i]
		}
	}
	return nil
}

// Test_RenderOnTemplate_NativeSidecar verifies that a profile container marked with RestartPolicy=Always is
// rendered as a native sidecar - an init container with the Always restart policy that still receives the
// shared container.all template - while an unmarked container stays a regular container.
func Test_RenderOnTemplate_NativeSidecar(t *testing.T) {
	templates := ProfileTemplates{
		&ProfileTemplate{
			Container: &ProfileContainerTemplate{
				All: &schedulerContainerApi.Generic{
					Environments: &schedulerContainerResourcesApi.Environments{
						Env: []core.EnvVar{{Name: "SHARED", Value: "1"}},
					},
				},
				Containers: schedulerContainerApi.Containers{
					"sidecar": schedulerContainerApi.Container{
						Core: &schedulerContainerResourcesApi.Core{
							Command:       []string{"run"},
							RestartPolicy: util.NewType(core.ContainerRestartPolicyAlways),
						},
					},
					"regular": schedulerContainerApi.Container{
						Core: &schedulerContainerResourcesApi.Core{
							Command: []string{"serve"},
						},
					},
				},
			},
		},
	}

	var pod core.PodTemplateSpec
	pod.Spec.Containers = []core.Container{{Name: "main"}}

	require.NoError(t, templates.RenderOnTemplate(&pod))

	// The native sidecar is an init container with the Always restart policy and the shared env.
	require.Len(t, pod.Spec.InitContainers, 1)
	sidecar := &pod.Spec.InitContainers[0]
	require.Equal(t, "sidecar", sidecar.Name)
	require.Equal(t, []string{"run"}, sidecar.Command)
	require.NotNil(t, sidecar.RestartPolicy)
	require.Equal(t, core.ContainerRestartPolicyAlways, *sidecar.RestartPolicy)
	require.Contains(t, sidecar.Env, core.EnvVar{Name: "SHARED", Value: "1"})

	// The regular profile container stays a regular container with the shared env and no restart policy.
	require.Nil(t, findRenderedContainer(pod.Spec.Containers, "sidecar"), "native sidecar must not also be a regular container")
	regular := findRenderedContainer(pod.Spec.Containers, "regular")
	require.NotNil(t, regular)
	require.Equal(t, []string{"serve"}, regular.Command)
	require.Nil(t, regular.RestartPolicy)
	require.Contains(t, regular.Env, core.EnvVar{Name: "SHARED", Value: "1"})
}
