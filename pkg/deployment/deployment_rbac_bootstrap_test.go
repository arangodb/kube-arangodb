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

package deployment

import (
	"testing"

	"github.com/stretchr/testify/require"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	"github.com/arangodb/kube-arangodb/pkg/util"
)

func Test_RBACBootstrapRequired(t *testing.T) {
	sidecarEnabled := api.DeploymentStatus{}
	sidecarEnabled.Conditions.Update(api.ConditionTypeGatewaySidecarEnabled, true, "", "")

	authenticated := api.DeploymentSpec{}
	unauthenticated := api.DeploymentSpec{
		Authentication: api.AuthenticationSpec{JWTSecretName: util.NewType(api.JWTSecretNameDisabled)},
	}

	t.Run("Authenticated with the gateway sidecar", func(t *testing.T) {
		require.True(t, rbacBootstrapRequired(authenticated, sidecarEnabled))
	})

	t.Run("Unauthenticated with the gateway sidecar", func(t *testing.T) {
		require.False(t, rbacBootstrapRequired(unauthenticated, sidecarEnabled))
	})

	t.Run("Authenticated without the gateway sidecar", func(t *testing.T) {
		require.False(t, rbacBootstrapRequired(authenticated, api.DeploymentStatus{}))
	})

	// ready is a status that passes every UpToDate check before the RBAC bootstrap one.
	ready := func() api.DeploymentStatus {
		status := sidecarEnabled.DeepCopy()
		status.AcceptedSpecVersion = util.NewType("v")
		status.AppliedVersion = "v"
		status.Conditions.Update(api.ConditionTypeSpecAccepted, true, "", "")
		status.Conditions.Update(api.ConditionTypeBootstrapCompleted, true, "", "")
		status.Conditions.Update(api.ConditionTypeReachable, true, "", "")
		return *status
	}

	t.Run("Unauthenticated deployment does not wait for the RBAC bootstrap", func(t *testing.T) {
		var d Deployment
		_, reason := d.isUpToDateStatus(unauthenticated, ready())
		require.NotEqual(t, "RBAC is not bootstrapped", reason)
	})

	t.Run("Authenticated deployment waits for the RBAC bootstrap", func(t *testing.T) {
		var d Deployment
		upToDate, reason := d.isUpToDateStatus(authenticated, ready())
		require.False(t, upToDate)
		require.Equal(t, "RBAC is not bootstrapped", reason)
	})
}
