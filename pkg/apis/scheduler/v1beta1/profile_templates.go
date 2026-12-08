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

package v1beta1

import (
	"sort"

	core "k8s.io/api/core/v1"

	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	kresources "github.com/arangodb/kube-arangodb/pkg/util/k8sutil/resources"
)

type ProfileTemplates []*ProfileTemplate

func (p ProfileTemplates) Sort() ProfileTemplates {
	sort.Slice(p, func(i, j int) bool {
		if a, b := p[i].GetPriority(), p[j].GetPriority(); a != b {
			return a > b
		}

		return false
	})

	return p
}

func (p ProfileTemplates) Merge() *ProfileTemplate {
	var z *ProfileTemplate

	for id := len(p) - 1; id >= 0; id-- {
		z = z.With(p[id])
	}

	return z
}

func (p ProfileTemplates) RenderOnTemplate(pod *core.PodTemplateSpec) error {
	return p.renderOnTemplate(pod, false)
}

// RenderOnTemplateWithInitContainers behaves like RenderOnTemplate but additionally applies the generic
// (container.all) template to the pod's init containers.
func (p ProfileTemplates) RenderOnTemplateWithInitContainers(pod *core.PodTemplateSpec) error {
	return p.renderOnTemplate(pod, true)
}

func (p ProfileTemplates) renderOnTemplate(pod *core.PodTemplateSpec, includeInitContainers bool) error {
	t := p.Merge()

	// Apply  ArangoSchedulerPod Spec
	if err := t.GetPod().Apply(pod); err != nil {
		return errors.Wrapf(err, "Error while rendering ArangoSchedulerPod")
	}

	// Native sidecars (containers marked with RestartPolicy=Always) are routed to the init containers, so the
	// kubelet starts them before and tears them down after the regular containers (letting a Job's pod complete).
	var nativeSidecars []string

	if c := t.GetContainer(); c != nil {
		for v := range c.Containers {
			if c.Containers[v].IsNativeSidecar() {
				if kresources.GetContainerIDByName(pod.Spec.InitContainers, v) == -1 {
					pod.Spec.InitContainers = append(pod.Spec.InitContainers, core.Container{Name: v})
				}
				nativeSidecars = append(nativeSidecars, v)
			} else if kresources.GetContainerIDByName(pod.Spec.Containers, v) == -1 {
				pod.Spec.Containers = append(pod.Spec.Containers, core.Container{Name: v})
			}
		}
	}

	// Apply Generic Containers Spec
	if err := t.GetContainer().ApplyGeneric(pod); err != nil {
		return errors.Wrapf(err, "Error while rendering ArangoSchedulerPod")
	}

	// Apply Generic Spec to Init Containers (opt-in), or - when not opted in - to just the native sidecars we
	// routed to the init containers, so they still receive the shared container.all template.
	if includeInitContainers {
		if err := t.GetContainer().ApplyGenericInit(pod); err != nil {
			return errors.Wrapf(err, "Error while rendering ArangoSchedulerPod init containers")
		}
	} else if len(nativeSidecars) > 0 {
		if err := t.GetContainer().ApplyGenericInitNamed(pod, nativeSidecars...); err != nil {
			return errors.Wrapf(err, "Error while rendering ArangoSchedulerPod native sidecars")
		}
	}

	// Apply Containers Spec
	if err := t.GetContainer().ApplyContainers(pod); err != nil {
		return errors.Wrapf(err, "Error while rendering ArangoSchedulerPod")
	}

	// Apply Default Containers Spec
	if err := t.GetContainer().ApplyDefault(pod); err != nil {
		return errors.Wrapf(err, "Error while rendering ArangoSchedulerPod")
	}

	return nil
}
