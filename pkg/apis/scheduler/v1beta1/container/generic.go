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

package container

import (
	core "k8s.io/api/core/v1"

	schedulerContainerResourcesApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1/container/resources"
	"github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1/interfaces"
	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
)

var _ interfaces.Pod[Generic] = &Generic{}

type Generic struct {
	// Environments keeps the environment variables for Container
	*schedulerContainerResourcesApi.Environments `json:",inline"`

	// VolumeMounts define volume mounts assigned to the Container
	*schedulerContainerResourcesApi.VolumeMounts `json:",inline"`

	// Security keeps the security settings for Container
	*schedulerContainerResourcesApi.Security `json:",inline"`
}

func (g *Generic) Apply(template *core.PodTemplateSpec) error {
	if g == nil {
		return nil
	}

	for id := range template.Spec.Containers {
		if err := shared.WithErrors(
			g.Environments.Apply(template, &template.Spec.Containers[id]),
			g.VolumeMounts.Apply(template, &template.Spec.Containers[id]),
			g.Security.Apply(template, &template.Spec.Containers[id]),
		); err != nil {
			return err
		}
	}

	return nil
}

// ApplyInit applies the generic values to all InitContainers. It is the companion to Apply, which targets
// the regular Containers.
func (g *Generic) ApplyInit(template *core.PodTemplateSpec) error {
	if g == nil {
		return nil
	}

	for id := range template.Spec.InitContainers {
		if err := shared.WithErrors(
			g.Environments.Apply(template, &template.Spec.InitContainers[id]),
			g.VolumeMounts.Apply(template, &template.Spec.InitContainers[id]),
			g.Security.Apply(template, &template.Spec.InitContainers[id]),
		); err != nil {
			return err
		}
	}

	return nil
}

// ApplyInitNamed applies the generic values to the named init containers only. It is used for native sidecars,
// which live in the init containers but still need the shared container.all template (envs, volume mounts,
// security context), without leaking it into unrelated user init containers.
func (g *Generic) ApplyInitNamed(template *core.PodTemplateSpec, names ...string) error {
	if g == nil || len(names) == 0 {
		return nil
	}

	want := make(map[string]bool, len(names))
	for _, n := range names {
		want[n] = true
	}

	for id := range template.Spec.InitContainers {
		if !want[template.Spec.InitContainers[id].Name] {
			continue
		}

		if err := shared.WithErrors(
			g.Environments.Apply(template, &template.Spec.InitContainers[id]),
			g.VolumeMounts.Apply(template, &template.Spec.InitContainers[id]),
			g.Security.Apply(template, &template.Spec.InitContainers[id]),
		); err != nil {
			return err
		}
	}

	return nil
}

func (g *Generic) GetEnvironments() *schedulerContainerResourcesApi.Environments {
	if g == nil || g.Environments == nil {
		return nil
	}

	return g.Environments
}

func (g *Generic) GetVolumeMounts() *schedulerContainerResourcesApi.VolumeMounts {
	if g == nil || g.VolumeMounts == nil {
		return nil
	}

	return g.VolumeMounts
}

func (g *Generic) With(other *Generic) *Generic {
	if g == nil && other == nil {
		return nil
	}

	if g == nil {
		return other.DeepCopy()
	}

	if other == nil {
		return g.DeepCopy()
	}

	return &Generic{
		Environments: g.Environments.With(other.Environments),
		VolumeMounts: g.VolumeMounts.With(other.VolumeMounts),
		Security:     g.Security.With(other.Security),
	}
}

func (g *Generic) Validate() error {
	if g == nil {
		return nil
	}

	return shared.WithErrors(
		shared.PrefixResourceErrors("containerEnvironments", g.Environments.Validate()),
		shared.PrefixResourceErrors("volumeMounts", g.VolumeMounts.Validate()),
		shared.PrefixResourceErrors("security", g.Security.Validate()),
	)
}
