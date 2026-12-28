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
	"github.com/arangodb/kube-arangodb/pkg/deployment/actions"
	"github.com/arangodb/kube-arangodb/pkg/util"
)

func upToDateTestStatus(upToDate bool) api.DeploymentStatus {
	status := api.DeploymentStatus{
		AppliedVersion:      "v1",
		AcceptedSpecVersion: util.NewType("v1"),
	}

	status.Conditions.Update(api.ConditionTypeSpecAccepted, true, "", "")
	status.Conditions.Update(api.ConditionTypeBootstrapCompleted, true, "", "")
	status.Conditions.Update(api.ConditionTypeReachable, true, "", "")
	status.Conditions.Update(api.ConditionTypeUpToDate, upToDate, "", "")

	m := api.MemberStatus{ID: "a"}
	m.Conditions.Update(api.ConditionTypeReady, true, "", "")
	status.Members.Coordinators = api.MemberStatusList{m}

	return status
}

func Test_isUpToDateStatus(t *testing.T) {
	d := &Deployment{}
	spec := api.DeploymentSpec{Mode: api.NewMode(api.DeploymentModeCluster)}

	for _, upToDate := range []bool{true, false} {
		t.Run(util.BoolSwitch(upToDate, "UpToDate", "NotUpToDate"), func(t *testing.T) {
			t.Run("Empty plan", func(t *testing.T) {
				ok, _ := d.isUpToDateStatus(spec, upToDateTestStatus(upToDate))
				require.True(t, ok)
			})

			t.Run("Only internal actions", func(t *testing.T) {
				status := upToDateTestStatus(upToDate)
				status.HighPriorityPlan = api.Plan{
					actions.NewClusterAction(api.ActionTypeSyncRBACPermissions),
					actions.NewAction(api.ActionTypeGatewayConfigPush, api.ServerGroupGateways, api.MemberStatus{ID: "g"}),
					actions.NewAction(api.ActionTypeMemberStatusSync, api.ServerGroupCoordinators, api.MemberStatus{ID: "a"}),
				}

				ok, reason := d.isUpToDateStatus(spec, status)
				require.True(t, ok, reason)
			})

			t.Run("Non internal action", func(t *testing.T) {
				status := upToDateTestStatus(upToDate)
				status.Plan = api.Plan{actions.NewAction(api.ActionTypeRotateMember, api.ServerGroupCoordinators, api.MemberStatus{ID: "a"})}

				ok, reason := d.isUpToDateStatus(spec, status)
				require.False(t, ok)
				require.Equal(t, "Plan is not empty", reason)
			})

			for _, c := range []api.ConditionType{api.ConditionTypeRestart, api.ConditionTypePendingRestart} {
				t.Run(string(c), func(t *testing.T) {
					status := upToDateTestStatus(upToDate)
					status.Members.Coordinators[0].Conditions.Update(c, true, "", "")

					ok, reason := d.isUpToDateStatus(spec, status)
					require.False(t, ok)
					require.Equal(t, "Pending restarts on members", reason)
				})
			}
		})
	}
}
