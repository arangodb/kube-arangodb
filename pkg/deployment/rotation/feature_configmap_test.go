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
	"testing"

	core "k8s.io/api/core/v1"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
	"github.com/arangodb/kube-arangodb/pkg/deployment/features"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/compare"
)

func withFeaturesConfigMapEnvFrom(c *core.Container) {
	c.EnvFrom = append(c.EnvFrom, core.EnvFromSource{
		ConfigMapRef: &core.ConfigMapEnvSource{
			LocalObjectReference: core.LocalObjectReference{Name: features.ConfigMapName()},
			Optional:             util.NewType[bool](true),
		},
	})
}

// Test_ArangoDContainers_FeaturesConfigMapEnvFrom verifies that adding the feature ConfigMap envFrom to a
// sidecar is a silent rotation (so upgrades do not restart sidecars), and that no change is skipped.
func Test_ArangoDContainers_FeaturesConfigMapEnvFrom(t *testing.T) {
	testCases := []TestCase{
		{
			name:   "feature ConfigMap added to sidecar is a silent rotation",
			spec:   buildPodSpec(addContainer(shared.ServerContainerName), addContainer("sidecar", withFeaturesConfigMapEnvFrom)),
			status: buildPodSpec(addContainer(shared.ServerContainerName), addContainer("sidecar")),

			TestCaseOverride: TestCaseOverride{
				expectedMode: compare.SilentRotation,
			},
		},
		{
			name:   "feature ConfigMap unchanged on sidecar is skipped",
			spec:   buildPodSpec(addContainer(shared.ServerContainerName), addContainer("sidecar", withFeaturesConfigMapEnvFrom)),
			status: buildPodSpec(addContainer(shared.ServerContainerName), addContainer("sidecar", withFeaturesConfigMapEnvFrom)),

			TestCaseOverride: TestCaseOverride{
				expectedMode: compare.SkippedRotation,
			},
		},
	}

	runTestCases(t)(testCases...)
}

func asNativeSidecar(c *core.Container) {
	c.RestartPolicy = util.NewType(core.ContainerRestartPolicyAlways)
}

// Test_InitContainers_FeaturesConfigMapEnvFrom verifies that, in init-container update mode, adding the
// feature ConfigMap envFrom to a native sidecar is a silent rotation (so upgrades do not restart the pod).
// In the default ignore mode init-container changes are already silent.
func Test_InitContainers_FeaturesConfigMapEnvFrom(t *testing.T) {
	updateMode := api.ServerGroupSpec{
		InitContainers: &api.ServerGroupInitContainers{
			Mode: api.ServerGroupInitContainerUpdateMode.New(),
		},
	}

	testCases := []TestCase{
		{
			name:      "feature ConfigMap added to native sidecar is a silent rotation",
			groupSpec: updateMode,
			spec:      buildPodSpec(addContainer(shared.ServerContainerName), addInitContainer("native-sidecar", asNativeSidecar, withFeaturesConfigMapEnvFrom)),
			status:    buildPodSpec(addContainer(shared.ServerContainerName), addInitContainer("native-sidecar", asNativeSidecar)),

			TestCaseOverride: TestCaseOverride{
				expectedMode: compare.SilentRotation,
			},
		},
	}

	runTestCases(t)(testCases...)
}
