//
// DISCLAIMER
//
// Copyright 2026 ArangoDB GmbH, Cologne, Germany
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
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
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil"
	"github.com/arangodb/kube-arangodb/pkg/util/kclient"
	"github.com/arangodb/kube-arangodb/pkg/util/tests"
)

func Test_CreateScaleMemberPlan_GatewayWaitsForCentralServices(t *testing.T) {
	const podName = "single-pod"

	// Feature flags are only set from the command line, enable the gateway for this test.
	gateway := features.Gateway().EnabledPointer()
	enabled := *gateway
	*gateway = true
	t.Cleanup(func() { *gateway = enabled })

	newDeployment := func() *api.ArangoDeployment {
		d := &api.ArangoDeployment{
			ObjectMeta: meta.ObjectMeta{Name: "deployment", Namespace: tests.FakeNamespace},
			Spec: api.DeploymentSpec{
				Mode:     api.NewMode(api.DeploymentModeSingle),
				Gateway:  &api.DeploymentSpecGateway{Enabled: util.NewType(true)},
				Gateways: &api.ServerGroupSpec{Count: util.NewType(1)},
			},
		}
		d.Status.Members.Single = api.MemberStatusList{{ID: "SNGL-1", Pod: &api.MemberPodStatus{Name: podName}}}
		d.Status.Conditions.Update(api.ConditionTypeGatewaySidecarEnabled, true, "", "")
		return d
	}

	newPod := func(sidecar, ready bool) *core.Pod {
		p := &core.Pod{
			ObjectMeta: meta.ObjectMeta{Name: podName, Namespace: tests.FakeNamespace, Labels: map[string]string{}},
		}
		if sidecar {
			p.Labels[k8sutil.LabelKeyArangoSidecar] = "yes"
		}
		p.Status.Conditions = []core.PodCondition{{Type: core.PodReady, Status: util.BoolSwitch(ready, core.ConditionTrue, core.ConditionFalse)}}
		return p
	}

	gatewayAdds := func(t *testing.T, d *api.ArangoDeployment, pod *core.Pod) int {
		b := kclient.NewFakeClientBuilder()
		if pod != nil {
			b = b.Add(pod)
		}
		c := &testContext{ArangoDeployment: d, Inspector: tests.NewInspector(t, b.Client())}

		n := 0
		for _, a := range newTestReconciler().createScaleMemberPlan(context.Background(), d, d.Spec, d.Status, c) {
			if a.Type == api.ActionTypeAddMember && a.Group == api.ServerGroupGateways {
				n++
			}
		}
		return n
	}

	t.Run("Serving pod without the integration sidecar", func(t *testing.T) {
		require.Equal(t, 0, gatewayAdds(t, newDeployment(), newPod(false, true)))
	})

	t.Run("Serving pod with the integration sidecar not ready", func(t *testing.T) {
		require.Equal(t, 0, gatewayAdds(t, newDeployment(), newPod(true, false)))
	})

	t.Run("Serving pod missing", func(t *testing.T) {
		require.Equal(t, 0, gatewayAdds(t, newDeployment(), nil))
	})

	t.Run("Serving pod with the integration sidecar ready", func(t *testing.T) {
		require.Equal(t, 1, gatewayAdds(t, newDeployment(), newPod(true, true)))
	})

	t.Run("Gateway sidecar condition not yet set in the same pass", func(t *testing.T) {
		for _, f := range []features.Feature{features.GatewayIntegration(), features.JWTRotation(), features.JWTAsymmetricKey()} {
			p := f.EnabledPointer()
			v := *p
			*p = true
			t.Cleanup(func() { *p = v })
		}

		d := newDeployment()
		d.Status.Conditions.Remove(api.ConditionTypeGatewaySidecarEnabled)
		d.Status.CurrentImage = &api.ImageInfo{ArangoDBVersion: "3.12.15", Enterprise: true}
		require.Equal(t, 0, gatewayAdds(t, d, newPod(false, true)))
	})

	t.Run("Gateway sidecar disabled", func(t *testing.T) {
		d := newDeployment()
		d.Status.Conditions.Update(api.ConditionTypeGatewaySidecarEnabled, false, "", "")
		require.Equal(t, 1, gatewayAdds(t, d, newPod(false, true)))
	})
}
