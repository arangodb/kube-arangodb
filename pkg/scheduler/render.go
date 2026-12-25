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

package scheduler

import (
	core "k8s.io/api/core/v1"

	schedulerApiv1beta1 "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1"
	"github.com/arangodb/kube-arangodb/pkg/deployment/features"
)

// RenderProfilesOnTemplate applies the resolved ArangoProfile templates onto the pod template. When the
// apply-profile-all-to-init-containers feature is enabled, the ArangoProfile container.all (generic)
// template is applied to the pod's init containers as well as its regular containers.
func RenderProfilesOnTemplate(templates schedulerApiv1beta1.ProfileTemplates, pod *core.PodTemplateSpec) error {
	if features.ProfileAllInitContainers().Enabled() {
		return templates.RenderOnTemplateWithInitContainers(pod)
	}

	return templates.RenderOnTemplate(pod)
}
