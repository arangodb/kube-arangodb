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

package reconcile

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	"github.com/arangodb/kube-arangodb/pkg/deployment/features"
	"github.com/arangodb/kube-arangodb/pkg/deployment/resources"
	"github.com/arangodb/kube-arangodb/pkg/util"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/kclient"
	"github.com/arangodb/kube-arangodb/pkg/util/tests"
)

func maintenanceTestDeployment() *api.ArangoDeployment {
	return &api.ArangoDeployment{
		ObjectMeta: meta.ObjectMeta{
			Name:      "deployment",
			Namespace: tests.FakeNamespace,
		},
	}
}

func maintenanceTestContext(t *testing.T, objects ...*core.ConfigMap) *testContext {
	c := kclient.NewFakeClient()

	for _, o := range objects {
		_, err := c.Kubernetes().CoreV1().ConfigMaps(tests.FakeNamespace).Create(context.Background(), o, meta.CreateOptions{})
		require.NoError(t, err)
	}

	return &testContext{Inspector: tests.NewInspector(t, c)}
}

func gatewayPushMember(id string, phase api.MemberPhase, hash string, served bool) api.MemberStatus {
	m := api.MemberStatus{ID: id, Phase: phase}

	if hash != "" {
		m.Conditions.UpdateWithHash(api.ConditionTypeGatewayConfig, served, "Config", "Config", hash)
	}

	return m
}

func Test_createGatewayConfigPushPlan(t *testing.T) {
	pushEnabled := features.GatewayConfigPush().EnabledPointer()
	defer func(v bool) { *pushEnabled = v }(*pushEnabled)
	*pushEnabled = true

	depl := maintenanceTestDeployment()

	spec := api.DeploymentSpec{
		Gateway: &api.DeploymentSpecGateway{
			Enabled:     util.NewType(true),
			Dynamic:     util.NewType(true),
			DynamicMode: util.NewType(api.GatewayDynamicModePush),
		},
	}

	cds := &core.ConfigMap{
		ObjectMeta: meta.ObjectMeta{
			Name:      resources.GetGatewayConfigMapName(depl.GetName(), "cds"),
			Namespace: tests.FakeNamespace,
		},
		Data: map[string]string{
			utilConstants.GatewayConfigChecksum: "desired",
		},
	}

	r := newTestReconciler()

	plan := func(ctx *testContext, members ...api.MemberStatus) api.Plan {
		var status api.DeploymentStatus
		status.Members.Gateways = members

		return r.createGatewayConfigPushPlan(context.Background(), depl, spec, status, ctx)
	}

	t.Run("Every gateway serves the desired version", func(t *testing.T) {
		require.Empty(t, plan(maintenanceTestContext(t, cds),
			gatewayPushMember("a", api.MemberPhaseCreated, "desired", true),
			gatewayPushMember("b", api.MemberPhaseCreated, "desired", true)))
	})

	t.Run("Only lagging gateways are pushed", func(t *testing.T) {
		p := plan(maintenanceTestContext(t, cds),
			gatewayPushMember("a", api.MemberPhaseCreated, "desired", true),
			gatewayPushMember("b", api.MemberPhaseCreated, "old", true),
			gatewayPushMember("c", api.MemberPhaseCreated, "", false),
			gatewayPushMember("d", api.MemberPhaseCreated, "desired", false),
			gatewayPushMember("e", api.MemberPhasePending, "old", true))

		require.Len(t, p, 3)

		for i, id := range []string{"b", "c", "d"} {
			require.Equal(t, api.ActionTypeGatewayConfigPush, p[i].Type)
			require.Equal(t, id, p[i].MemberID)
		}
	})

	t.Run("Nothing is pushed before the config is rendered", func(t *testing.T) {
		require.Empty(t, plan(maintenanceTestContext(t),
			gatewayPushMember("a", api.MemberPhaseCreated, "old", true)))
	})
}

func rbacSyncTestStatus(hash string, synced bool) api.DeploymentStatus {
	var status api.DeploymentStatus

	status.Conditions.Update(api.ConditionTypeBootstrapCompleted, true, "", "")
	status.Conditions.Update(api.ConditionTypeGatewaySidecarEnabled, true, "", "")

	if synced {
		status.Conditions.UpdateWithHash(api.ConditionTypeRBACBootstrapped, true, "", "", hash)
	}

	return status
}

func Test_createSyncRBACPermissionsPlan(t *testing.T) {
	depl := maintenanceTestDeployment()
	r := newTestReconciler()

	checksum, err := rbacPermissionsChecksum(noBoundPolicies)
	require.NoError(t, err)

	plan := func(status api.DeploymentStatus) api.Plan {
		return r.createSyncRBACPermissionsPlan(context.Background(), depl, api.DeploymentSpec{}, status, maintenanceTestContext(t))
	}

	t.Run("Synced state matches", func(t *testing.T) {
		require.Empty(t, plan(rbacSyncTestStatus(checksum, true)))
	})

	t.Run("Desired state changed", func(t *testing.T) {
		p := plan(rbacSyncTestStatus("changed", true))
		require.Len(t, p, 1)
		require.Equal(t, api.ActionTypeSyncRBACPermissions, p[0].Type)
	})

	t.Run("Not synced yet", func(t *testing.T) {
		require.Len(t, plan(rbacSyncTestStatus("", false)), 1)
	})

	t.Run("Synced before the checksum was kept", func(t *testing.T) {
		require.Len(t, plan(rbacSyncTestStatus("", true)), 1)
	})

	t.Run("Not bootstrapped", func(t *testing.T) {
		status := rbacSyncTestStatus("", false)
		status.Conditions.Remove(api.ConditionTypeBootstrapCompleted)
		require.Empty(t, plan(status))
	})

	t.Run("Resync is planned whatever the checksum", func(t *testing.T) {
		p := r.createSyncRBACPermissionsResyncPlan(context.Background(), depl, api.DeploymentSpec{}, rbacSyncTestStatus(checksum, true), maintenanceTestContext(t))
		require.Len(t, p, 1)
		require.Equal(t, api.ActionTypeSyncRBACPermissions, p[0].Type)
	})
}

func Test_rbacPermissionsChecksum(t *testing.T) {
	empty, err := rbacPermissionsChecksum(noBoundPolicies)
	require.NoError(t, err)

	again, err := rbacPermissionsChecksum(noBoundPolicies)
	require.NoError(t, err)
	require.Equal(t, empty, again)

	bound, err := rbacPermissionsChecksum(func(roleName string) ([]string, error) {
		if roleName == managedRoleName(predefinedRoles[1].Name) {
			return []string{"policy"}, nil
		}
		return nil, nil
	})
	require.NoError(t, err)
	require.NotEqual(t, empty, bound)
}

func Test_cachedBoundPolicies(t *testing.T) {
	calls := map[string]int{}

	f := cachedBoundPolicies(func(roleName string) ([]string, error) {
		calls[roleName]++
		return []string{roleName}, nil
	})

	for i := 0; i < 2; i++ {
		v, err := f("a")
		require.NoError(t, err)
		require.Equal(t, []string{"a"}, v)
	}

	require.Equal(t, 1, calls["a"])
}
