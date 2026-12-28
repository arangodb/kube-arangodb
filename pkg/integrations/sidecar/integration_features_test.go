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

package sidecar

import (
	"testing"

	"github.com/stretchr/testify/require"
	core "k8s.io/api/core/v1"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	schedulerContainerResourcesApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1/container/resources"
	"github.com/arangodb/kube-arangodb/pkg/deployment/features"
	"github.com/arangodb/kube-arangodb/pkg/util"
)

func Test_NewIntegration_FIPS140(t *testing.T) {
	env := core.EnvVar{Name: "DEPLOYMENT_FEATURE_FIPS140", Value: features.Enabled}

	for _, enabled := range []bool{false, true} {
		t.Run(util.BoolSwitch(enabled, "Enabled", "Disabled"), func(t *testing.T) {
			p := features.FIPS140().EnabledPointer()
			previous := *p
			t.Cleanup(func() { *p = previous })
			*p = enabled

			pt, err := NewIntegration("test", api.DeploymentSpec{}, api.DeploymentStatus{},
				&schedulerContainerResourcesApi.Image{Image: util.NewType("image")}, nil, false)
			require.NoError(t, err)

			envs := pt.Container.Containers[ContainerName].Environments.Env
			if enabled {
				require.Contains(t, envs, env)
			} else {
				for _, e := range envs {
					require.NotEqual(t, env.Name, e.Name)
				}
			}

			// Only the sidecar gets the feature, not the containers next to it
			require.NotContains(t, pt.Container.All.Environments.Env, env)
		})
	}
}
