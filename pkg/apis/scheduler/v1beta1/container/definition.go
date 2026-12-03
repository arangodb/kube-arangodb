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
	"github.com/arangodb/kube-arangodb/pkg/util"
	kresources "github.com/arangodb/kube-arangodb/pkg/util/k8sutil/resources"
)

// IsNativeSidecar reports whether the container is marked as a Kubernetes native sidecar (Core.RestartPolicy
// set to Always), i.e. it must be rendered as an init container with the Always restart policy.
func (c Container) IsNativeSidecar() bool {
	return c.Core != nil && c.Core.RestartPolicy != nil && *c.Core.RestartPolicy == core.ContainerRestartPolicyAlways
}

type Containers map[string]Container

func (c *Containers) ExtendContainers(spec *Container, names ...string) {
	if c == nil {
		return
	}

	r := c.DeepCopy()

	if r == nil {
		r = Containers{}
	}

	for _, n := range names {
		if v, ok := r[n]; ok {
			r[n] = util.TypeOrDefault(v.With(spec))
		} else {
			r[n] = util.TypeOrDefault(spec.DeepCopy())
		}
	}

	*c = r
}

func (c Containers) Apply(template *core.PodTemplateSpec) error {
	if len(c) == 0 {
		return nil
	}

	for k, v := range c {
		// A native sidecar is routed to the init containers during placement (RestartPolicy=Always); apply its
		// spec in place there rather than creating a duplicate regular container.
		if id := kresources.GetContainerIDByName(template.Spec.InitContainers, k); id >= 0 {
			if err := v.Apply(template, &template.Spec.InitContainers[id]); err != nil {
				return err
			}
			continue
		}

		if id := kresources.GetContainerIDByName(template.Spec.Containers, k); id >= 0 {
			if err := v.Apply(template, &template.Spec.Containers[id]); err != nil {
				return err
			}
		} else {
			id = len(template.Spec.Containers)

			template.Spec.Containers = append(template.Spec.Containers, core.Container{
				Name: k,
			})

			if err := v.Apply(template, &template.Spec.Containers[id]); err != nil {
				return err
			}
		}
	}

	return nil
}

func (c Containers) With(other Containers) Containers {
	if len(c) == 0 && len(other) == 0 {
		return nil
	}

	if len(c) == 0 {
		return other.DeepCopy()
	}

	if len(other) == 0 {
		return c.DeepCopy()
	}

	ret := Containers{}

	for k, v := range c {
		if v1, ok := other[k]; !ok {
			ret[k] = v
		} else {
			ret[k] = util.TypeOrDefault(v.With(&v1))
		}
	}

	for k, v := range other {
		if _, ok := c[k]; !ok {
			ret[k] = v
		}
	}

	return ret
}

func (c Containers) Validate() error {
	return shared.ValidateMap(c, func(s string, container Container) error {
		if err := shared.ValidateResourceName(s); err != nil {
			return err
		}

		if err := container.Validate(); err != nil {
			return err
		}

		return nil
	})
}

var _ interfaces.Container[Container] = &Container{}

type Container struct {
	// Core keeps the core settings for Container
	*schedulerContainerResourcesApi.Core `json:",inline"`

	// Security keeps the security settings for Container
	*schedulerContainerResourcesApi.Security `json:",inline"`

	// Environments keeps the environment variables for Container
	*schedulerContainerResourcesApi.Environments `json:",inline"`

	// Image define default image used for the Container
	*schedulerContainerResourcesApi.Image `json:",inline"`

	// Resources define resources assigned to the Container
	*schedulerContainerResourcesApi.Resources `json:",inline"`

	// VolumeMounts define volume mounts assigned to the Container
	*schedulerContainerResourcesApi.VolumeMounts `json:",inline"`

	// Probes define probes assigned to the Container
	*schedulerContainerResourcesApi.Probes `json:",inline"`

	// Networking define networking assigned to the Container
	*schedulerContainerResourcesApi.Networking `json:",inline"`

	// Lifecycle define lifecycle assigned to the Container
	*schedulerContainerResourcesApi.Lifecycle `json:",inline"`
}

func (c *Container) Apply(template *core.PodTemplateSpec, container *core.Container) error {
	if c == nil {
		return nil
	}

	return shared.WithErrors(
		c.Core.Apply(template, container),
		c.Security.Apply(template, container),
		c.Environments.Apply(template, container),
		c.Image.Apply(template, container),
		c.Resources.Apply(template, container),
		c.VolumeMounts.Apply(template, container),
		c.Probes.Apply(template, container),
		c.Networking.Apply(template, container),
		c.Lifecycle.Apply(template, container),
	)
}

func (c *Container) GetCore() *schedulerContainerResourcesApi.Core {
	if c == nil || c.Core == nil {
		return nil
	}

	return c.Core
}

func (c *Container) GetImage() *schedulerContainerResourcesApi.Image {
	if c == nil || c.Image == nil {
		return nil
	}

	return c.Image
}

func (c *Container) GetResources() *schedulerContainerResourcesApi.Resources {
	if c == nil || c.Resources == nil {
		return nil
	}

	return c.Resources
}

func (c *Container) GetSecurity() *schedulerContainerResourcesApi.Security {
	if c == nil || c.Security == nil {
		return nil
	}

	return c.Security
}

func (c *Container) GetEnvironments() *schedulerContainerResourcesApi.Environments {
	if c == nil || c.Environments == nil {
		return nil
	}

	return c.Environments
}

func (c *Container) GetVolumeMounts() *schedulerContainerResourcesApi.VolumeMounts {
	if c == nil || c.VolumeMounts == nil {
		return nil
	}

	return c.VolumeMounts
}

func (c *Container) GetProbes() *schedulerContainerResourcesApi.Probes {
	if c == nil || c.Probes == nil {
		return nil
	}

	return c.Probes
}

func (c *Container) GetNetworking() *schedulerContainerResourcesApi.Networking {
	if c == nil || c.Networking == nil {
		return nil
	}

	return c.Networking
}

func (c *Container) GetLifecycle() *schedulerContainerResourcesApi.Lifecycle {
	if c == nil || c.Lifecycle == nil {
		return nil
	}

	return c.Lifecycle
}

func (c *Container) With(other *Container) *Container {
	if c == nil && other == nil {
		return nil
	}

	if c == nil {
		return other.DeepCopy()
	}

	if other == nil {
		return c.DeepCopy()
	}

	return &Container{
		Core:         c.Core.With(other.Core),
		Security:     c.Security.With(other.Security),
		Environments: c.Environments.With(other.Environments),
		Image:        c.Image.With(other.Image),
		Resources:    c.Resources.With(other.Resources),
		VolumeMounts: c.VolumeMounts.With(other.VolumeMounts),
		Lifecycle:    c.Lifecycle.With(other.Lifecycle),
		Networking:   c.Networking.With(other.Networking),
		Probes:       c.Probes.With(other.Probes),
	}
}

func (c *Container) Validate() error {
	if c == nil {
		return nil
	}

	return shared.WithErrors(
		shared.PrefixResourceErrors("core", c.Core.Validate()),
		shared.PrefixResourceErrors("containerSecurity", c.Security.Validate()),
		shared.PrefixResourceErrors("containerEnvironments", c.Environments.Validate()),
		shared.PrefixResourceErrors("containerResources", c.Image.Validate()),
		shared.PrefixResourceErrors("containerImage", c.Resources.Validate()),
		shared.PrefixResourceErrors("volumeMounts", c.VolumeMounts.Validate()),
		shared.PrefixResourceErrors("lifecycle", c.Lifecycle.Validate()),
		shared.PrefixResourceErrors("networking", c.Networking.Validate()),
		shared.PrefixResourceErrors("probes", c.Probes.Validate()),
	)
}
