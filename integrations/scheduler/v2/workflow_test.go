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

package v2

import (
	"context"
	goStrings "strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	helmRelease "helm.sh/helm/v3/pkg/release"
	authorizationApi "k8s.io/api/authorization/v1"
	core "k8s.io/api/core/v1"
	apiErrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	kubernetesFake "k8s.io/client-go/kubernetes/fake"
	k8sTesting "k8s.io/client-go/testing"

	pbSchedulerV2 "github.com/arangodb/kube-arangodb/integrations/scheduler/v2/definition"
	"github.com/arangodb/kube-arangodb/pkg/apis/platform"
	platformApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1"
	sharedApi "github.com/arangodb/kube-arangodb/pkg/apis/shared/v1"
	"github.com/arangodb/kube-arangodb/pkg/deployment/features"
	versionedFake "github.com/arangodb/kube-arangodb/pkg/generated/clientset/versioned/fake"
	"github.com/arangodb/kube-arangodb/pkg/util"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/helm"
	"github.com/arangodb/kube-arangodb/pkg/util/kclient"
	"github.com/arangodb/kube-arangodb/pkg/util/tests"
	"github.com/arangodb/kube-arangodb/pkg/util/tests/tgrpc"
)

// mockWorkflowOperator creates the ready charts, and does what the API server and the operator do with a changed
// workflow until its release is installed: sets the generation, and the conditions evaluated for it. A workflow without
// any conditions returned is not handled.
func mockWorkflowOperator(t *testing.T, client kclient.Client, ns string, handle func(wf *platformApi.ArangoPlatformWorkflow) (sharedApi.ConditionType, bool, string), charts ...string) {
	spec := platformApi.ArangoPlatformChartSpec{Definition: sharedApi.Data("chart")}

	for _, name := range charts {
		_, err := client.Arango().PlatformV1().ArangoPlatformCharts(ns).Create(context.Background(), &platformApi.ArangoPlatformChart{
			ObjectMeta: meta.ObjectMeta{Name: name, Namespace: ns},
			Spec:       spec,
			Status: platformApi.ArangoPlatformChartStatus{
				Conditions: sharedApi.ConditionList{
					{Type: platformApi.SpecValidCondition, Status: core.ConditionTrue},
					{Type: platformApi.ReadyCondition, Status: core.ConditionTrue},
				},
				Info: &platformApi.ChartStatusInfo{
					Definition: spec.Definition,
					Checksum:   spec.Checksum(),
					Valid:      true,
					Details:    &platformApi.ChartDetails{Name: name, Version: "1.0.0"},
				},
			},
		}, meta.CreateOptions{})
		require.NoError(t, err)
	}

	resource := platformApi.SchemeGroupVersion.WithResource(platform.ArangoPlatformWorkflowResourcePlural)
	fake := client.Arango().(*versionedFake.Clientset)

	fake.PrependReactor("*", platform.ArangoPlatformWorkflowResourcePlural, func(action k8sTesting.Action) (bool, runtime.Object, error) {
		// CreateAction and UpdateAction have the same interface
		change, ok := action.(k8sTesting.UpdateAction)
		if !ok || action.GetSubresource() != "" {
			return false, nil, nil
		}

		wf := change.GetObject().(*platformApi.ArangoPlatformWorkflow).DeepCopy()
		wf.Generation++

		stored := wf.DeepCopy()

		if condition, status, message := handle(wf); condition != "" {
			if condition == platformApi.InstalledCondition {
				// The operator installs only a valid configuration
				stored.Status.Conditions.UpdateWithRevision(platformApi.ConfigurationValidCondition, true, "Configuration is valid", "Configuration is valid", util.NewType(wf.Generation))
			}

			stored.Status.Conditions.UpdateWithRevision(condition, status, message, message, util.NewType(wf.Generation))
		}

		if action.GetVerb() == "create" {
			return true, wf, fake.Tracker().Create(resource, stored, ns)
		}

		return true, wf, fake.Tracker().Update(resource, stored, ns)
	})
}

// validWorkflow is the operator which finds the configuration of every workflow valid
func validWorkflow(*platformApi.ArangoPlatformWorkflow) (sharedApi.ConditionType, bool, string) {
	return platformApi.ConfigurationValidCondition, true, "Configuration is valid"
}

func Test_Workflow(t *testing.T) {
	*features.SchedulerV2Workflow().EnabledPointer() = true
	t.Cleanup(func() { features.SchedulerV2Workflow().Reset() })

	ctx, c := context.WithCancel(context.Background())
	defer c()

	scheduler, ns, client, _ := MockClient(t, ctx, func(c Configuration) Configuration {
		c.Deployment = "test-deployment"
		// Mirror the sidecar default: MaxHistory is not set via a flag, so it is 0. The CRD requires >= 1,
		// so the workflow spec must not carry it unless an explicit option is provided.
		c.MaxHistory = 0
		return c
	})

	values, err := helm.NewValues(map[string]string{"A": "B"})
	require.NoError(t, err)

	workflows := client.Arango().PlatformV1().ArangoPlatformWorkflows(ns)

	mockWorkflowOperator(t, client, ns, validWorkflow, "chart", "chart-v2", "chart-v3")

	t.Run("InstallV2 creates the workflow instead of calling Helm", func(t *testing.T) {
		_, err := scheduler.InstallV2(ctx, &pbSchedulerV2.SchedulerV2InstallV2Request{
			Name:   "app",
			Chart:  "chart",
			Values: [][]byte{values},
		})
		require.NoError(t, err)

		wf, err := workflows.Get(ctx, "app", meta.GetOptions{})
		require.NoError(t, err)

		require.NotNil(t, wf.Spec.Deployment)
		require.Equal(t, "test-deployment", wf.Spec.Deployment.Name)
		require.NotNil(t, wf.Spec.Chart)
		require.Equal(t, "chart", wf.Spec.Chart.Name)
		require.NotEmpty(t, wf.Spec.Values)
		require.Equal(t, "test-deployment", wf.GetLabels()[utilConstants.LabelArangoDBDeploymentName])
	})

	t.Run("UpgradeV2 updates the workflow spec", func(t *testing.T) {
		_, err := scheduler.UpgradeV2(ctx, &pbSchedulerV2.SchedulerV2UpgradeV2Request{
			Name:  "app",
			Chart: "chart-v2",
			Options: &pbSchedulerV2.SchedulerV2UpgradeV2RequestOptions{
				MaxHistory: util.NewType[int32](3),
			},
		})
		require.NoError(t, err)

		wf, err := workflows.Get(ctx, "app", meta.GetOptions{})
		require.NoError(t, err)

		require.Equal(t, "chart-v2", wf.Spec.Chart.Name)
		require.NotNil(t, wf.Spec.Upgrade)
		require.NotNil(t, wf.Spec.Upgrade.MaxHistory)
		require.Equal(t, 3, *wf.Spec.Upgrade.MaxHistory)
	})

	t.Run("UpgradeV2 without MaxHistory defaults to a valid value", func(t *testing.T) {
		// The configured MaxHistory may be unset (0); the CRD requires >= 1, so with no option the sidecar
		// must default MaxHistory to 10 (never emit an invalid 0).
		_, err := scheduler.UpgradeV2(ctx, &pbSchedulerV2.SchedulerV2UpgradeV2Request{
			Name:  "app",
			Chart: "chart-v3",
		})
		require.NoError(t, err)

		wf, err := workflows.Get(ctx, "app", meta.GetOptions{})
		require.NoError(t, err)

		require.Equal(t, "chart-v3", wf.Spec.Chart.Name)
		require.NotNil(t, wf.Spec.Upgrade)
		require.NotNil(t, wf.Spec.Upgrade.MaxHistory)
		require.Equal(t, 10, *wf.Spec.Upgrade.MaxHistory)
	})

	t.Run("Uninstall removes the workflow", func(t *testing.T) {
		_, err := scheduler.Uninstall(ctx, &pbSchedulerV2.SchedulerV2UninstallRequest{
			Name: "app",
		})
		require.NoError(t, err)

		_, err = workflows.Get(ctx, "app", meta.GetOptions{})
		require.True(t, apiErrors.IsNotFound(err))
	})

	t.Run("Uninstall of a missing workflow is NotFound", func(t *testing.T) {
		_, err := scheduler.Uninstall(ctx, &pbSchedulerV2.SchedulerV2UninstallRequest{
			Name: "missing",
		})
		tgrpc.AsGRPCError(t, err).Code(t, codes.NotFound)
	})

	t.Run("Install fails, as the workflow can not manage a chart sent in the request", func(t *testing.T) {
		_, err := scheduler.Install(ctx, &pbSchedulerV2.SchedulerV2InstallRequest{
			Name:   "v1",
			Chart:  []byte("chart"),
			Values: values,
		})
		tgrpc.AsGRPCError(t, err).Code(t, codes.FailedPrecondition)

		_, err = workflows.Get(ctx, "v1", meta.GetOptions{})
		require.True(t, apiErrors.IsNotFound(err))
	})

	t.Run("Upgrade fails, as the workflow can not manage a chart sent in the request", func(t *testing.T) {
		_, err := scheduler.Upgrade(ctx, &pbSchedulerV2.SchedulerV2UpgradeRequest{
			Name:   "v1",
			Chart:  []byte("chart"),
			Values: values,
		})
		tgrpc.AsGRPCError(t, err).Code(t, codes.FailedPrecondition)

		_, err = workflows.Get(ctx, "v1", meta.GetOptions{})
		require.True(t, apiErrors.IsNotFound(err))
	})
}

func Test_Workflow_List(t *testing.T) {
	*features.SchedulerV2Workflow().EnabledPointer() = true
	t.Cleanup(func() { features.SchedulerV2Workflow().Reset() })

	ctx, c := context.WithCancel(context.Background())
	defer c()

	scheduler, ns, client, _ := MockClient(t, ctx, func(c Configuration) Configuration {
		c.Deployment = "test-deployment"
		return c
	})

	workflows := client.Arango().PlatformV1().ArangoPlatformWorkflows(ns)

	mockWorkflowOperator(t, client, ns, validWorkflow, "chart", "chart-v2", "chart-v3")

	install := func(t *testing.T, name string, labels map[string]string) {
		_, err := scheduler.InstallV2(ctx, &pbSchedulerV2.SchedulerV2InstallV2Request{
			Name:  name,
			Chart: "chart",
			Options: &pbSchedulerV2.SchedulerV2InstallV2RequestOptions{
				Labels: labels,
			},
		})
		require.NoError(t, err)
	}

	list := func(t *testing.T, selectors map[string]string) map[string]*pbSchedulerV2.SchedulerV2Release {
		resp, err := scheduler.List(ctx, &pbSchedulerV2.SchedulerV2ListRequest{
			Options: &pbSchedulerV2.SchedulerV2ListRequestOptions{
				Selectors: selectors,
			},
		})
		require.NoError(t, err)
		return resp.GetReleases()
	}

	install(t, "dev", map[string]string{"environment": "dev"})
	install(t, "prod", map[string]string{"environment": "prod"})

	// A workflow of another deployment.
	_, err := workflows.Create(ctx, &platformApi.ArangoPlatformWorkflow{
		ObjectMeta: meta.ObjectMeta{
			Name:      "other",
			Namespace: ns,
			Labels: map[string]string{
				utilConstants.LabelArangoDBDeploymentName: "other-deployment",
				"environment": "dev",
			},
		},
	}, meta.CreateOptions{})
	require.NoError(t, err)

	// A workflow that is being deleted.
	_, err = workflows.Create(ctx, &platformApi.ArangoPlatformWorkflow{
		ObjectMeta: meta.ObjectMeta{
			Name:              "deleted",
			Namespace:         ns,
			DeletionTimestamp: util.NewType(meta.Now()),
			Finalizers:        []string{"test"},
			Labels: map[string]string{
				utilConstants.LabelArangoDBDeploymentName: "test-deployment",
				"environment": "dev",
			},
		},
	}, meta.CreateOptions{})
	require.NoError(t, err)

	t.Run("Without selectors lists the workflows of the deployment", func(t *testing.T) {
		// The operator does not run here, so there are no Helm releases: the result comes from the workflows.
		releases := list(t, nil)

		require.Len(t, releases, 2)
		require.Contains(t, releases, "dev")
		require.Contains(t, releases, "prod")
	})

	t.Run("Selects by a label of the request", func(t *testing.T) {
		releases := list(t, map[string]string{"environment": "dev"})

		require.Len(t, releases, 1)
		require.Contains(t, releases, "dev")
		require.Equal(t, map[string]string{
			utilConstants.LabelArangoDBDeploymentName: "test-deployment",
			"environment": "dev",
		}, releases["dev"].GetLabels())
	})

	t.Run("Does not select workflows of another deployment", func(t *testing.T) {
		releases := list(t, map[string]string{utilConstants.LabelArangoDBDeploymentName: "other-deployment"})

		require.Empty(t, releases)
	})

	t.Run("Selects nothing for an unknown label value", func(t *testing.T) {
		releases := list(t, map[string]string{"environment": "test"})

		require.Empty(t, releases)
	})

	t.Run("Status returns the labels of the request", func(t *testing.T) {
		resp, err := scheduler.Status(ctx, &pbSchedulerV2.SchedulerV2StatusRequest{Name: "dev"})
		require.NoError(t, err)

		require.Equal(t, "dev", resp.GetRelease().GetName())
		require.Equal(t, map[string]string{
			utilConstants.LabelArangoDBDeploymentName: "test-deployment",
			"environment": "dev",
		}, resp.GetRelease().GetLabels())
	})

	t.Run("Status of a missing workflow is NotFound", func(t *testing.T) {
		_, err := scheduler.Status(ctx, &pbSchedulerV2.SchedulerV2StatusRequest{Name: "missing"})
		tgrpc.AsGRPCError(t, err).Code(t, codes.NotFound)
	})

	t.Run("Status of a workflow of another deployment is NotFound", func(t *testing.T) {
		_, err := scheduler.Status(ctx, &pbSchedulerV2.SchedulerV2StatusRequest{Name: "other"})
		tgrpc.AsGRPCError(t, err).Code(t, codes.NotFound)
	})
}

func Test_Workflow_Upgrade_Labels(t *testing.T) {
	*features.SchedulerV2Workflow().EnabledPointer() = true
	t.Cleanup(func() { features.SchedulerV2Workflow().Reset() })

	ctx, c := context.WithCancel(context.Background())
	defer c()

	scheduler, ns, client, _ := MockClient(t, ctx, func(c Configuration) Configuration {
		c.Deployment = "test-deployment"
		return c
	})

	workflows := client.Arango().PlatformV1().ArangoPlatformWorkflows(ns)

	mockWorkflowOperator(t, client, ns, validWorkflow, "chart", "chart-v2", "chart-v3")

	_, err := scheduler.InstallV2(ctx, &pbSchedulerV2.SchedulerV2InstallV2Request{
		Name:    "app",
		Chart:   "chart",
		Options: &pbSchedulerV2.SchedulerV2InstallV2RequestOptions{Labels: map[string]string{"environment": "dev", "team": "a"}},
	})
	require.NoError(t, err)

	// As with the install, the labels of the request are set on the workflow, which is all the call changes
	resp, err := scheduler.UpgradeV2(ctx, &pbSchedulerV2.SchedulerV2UpgradeV2Request{
		Name:    "app",
		Chart:   "chart",
		Options: &pbSchedulerV2.SchedulerV2UpgradeV2RequestOptions{Labels: map[string]string{"environment": "prod", "tier": "x"}},
	})
	require.NoError(t, err)

	// The labels of the request are merged into the ones of the workflow, as Helm merges them on a release
	expected := map[string]string{
		utilConstants.LabelArangoDBDeploymentName: "test-deployment",
		"environment": "prod",
		"team":        "a",
		"tier":        "x",
	}

	require.Equal(t, expected, resp.GetAfter().GetLabels())

	wf, err := workflows.Get(ctx, "app", meta.GetOptions{})
	require.NoError(t, err)
	require.Equal(t, expected, wf.GetLabels())

	list, err := scheduler.List(ctx, &pbSchedulerV2.SchedulerV2ListRequest{
		Options: &pbSchedulerV2.SchedulerV2ListRequestOptions{Selectors: map[string]string{"environment": "prod", "tier": "x"}},
	})
	require.NoError(t, err)
	require.Contains(t, list.GetReleases(), "app")
}

func Test_Workflow_Values(t *testing.T) {
	*features.SchedulerV2Workflow().EnabledPointer() = true
	t.Cleanup(func() { features.SchedulerV2Workflow().Reset() })

	ctx, c := context.WithCancel(context.Background())
	defer c()

	scheduler, ns, client, _ := MockClient(t, ctx, func(c Configuration) Configuration {
		c.Deployment = "test-deployment"
		return c
	})

	workflows := client.Arango().PlatformV1().ArangoPlatformWorkflows(ns)

	mockWorkflowOperator(t, client, ns, validWorkflow, "chart", "chart-v2", "chart-v3")

	requested, err := helm.NewValues(map[string]string{"A": "B"})
	require.NoError(t, err)

	rendered, err := helm.NewValues(map[string]string{"A": "B", "C": "D"})
	require.NoError(t, err)

	// check asserts the values of the release in the Status and List calls
	check := func(t *testing.T, name string, expected []byte) {
		status, err := scheduler.Status(ctx, &pbSchedulerV2.SchedulerV2StatusRequest{Name: name})
		require.NoError(t, err)
		require.JSONEq(t, string(expected), string(status.GetRelease().GetValues()))

		list, err := scheduler.List(ctx, &pbSchedulerV2.SchedulerV2ListRequest{})
		require.NoError(t, err)
		require.JSONEq(t, string(expected), string(list.GetReleases()[name].GetValues()))
	}

	t.Run("Requested values are returned until the operator renders them", func(t *testing.T) {
		resp, err := scheduler.InstallV2(ctx, &pbSchedulerV2.SchedulerV2InstallV2Request{Name: "app", Chart: "chart", Values: [][]byte{requested}})
		require.NoError(t, err)
		require.JSONEq(t, string(requested), string(resp.GetRelease().GetValues()))

		check(t, "app", requested)
	})

	t.Run("Requested values of an upgrade are returned", func(t *testing.T) {
		resp, err := scheduler.UpgradeV2(ctx, &pbSchedulerV2.SchedulerV2UpgradeV2Request{Name: "app", Chart: "chart", Values: [][]byte{rendered}})
		require.NoError(t, err)
		require.JSONEq(t, string(requested), string(resp.GetBefore().GetValues()))
		require.JSONEq(t, string(rendered), string(resp.GetAfter().GetValues()))

		check(t, "app", rendered)
	})

	t.Run("Rendered values are returned once the operator set them", func(t *testing.T) {
		wf, err := workflows.Get(ctx, "app", meta.GetOptions{})
		require.NoError(t, err)

		wf.Spec.Values = sharedApi.Any(requested)
		wf.Status.Values = sharedApi.Any(rendered)

		_, err = workflows.Update(ctx, wf, meta.UpdateOptions{})
		require.NoError(t, err)

		_, err = workflows.UpdateStatus(ctx, wf, meta.UpdateOptions{})
		require.NoError(t, err)

		check(t, "app", rendered)
	})

	t.Run("Requested values are not returned for a release without values", func(t *testing.T) {
		wf, err := workflows.Get(ctx, "app", meta.GetOptions{})
		require.NoError(t, err)

		wf.Status.Values = nil
		wf.Status.Release = &platformApi.ArangoPlatformWorkflowStatusRelease{Name: "app", Version: 1}

		_, err = workflows.UpdateStatus(ctx, wf, meta.UpdateOptions{})
		require.NoError(t, err)

		status, err := scheduler.Status(ctx, &pbSchedulerV2.SchedulerV2StatusRequest{Name: "app"})
		require.NoError(t, err)
		require.Empty(t, status.GetRelease().GetValues())

		list, err := scheduler.List(ctx, &pbSchedulerV2.SchedulerV2ListRequest{})
		require.NoError(t, err)
		require.Empty(t, list.GetReleases()["app"].GetValues())
	})

	t.Run("Release without values has none", func(t *testing.T) {
		resp, err := scheduler.InstallV2(ctx, &pbSchedulerV2.SchedulerV2InstallV2Request{Name: "empty", Chart: "chart"})
		require.NoError(t, err)
		require.Empty(t, resp.GetRelease().GetValues())
	})
}

func Test_Workflow_Wait(t *testing.T) {
	*features.SchedulerV2Workflow().EnabledPointer() = true
	t.Cleanup(func() { features.SchedulerV2Workflow().Reset() })

	ctx, c := context.WithCancel(context.Background())
	defer c()

	scheduler, ns, client, _ := MockClient(t, ctx, func(c Configuration) Configuration {
		c.Deployment = "test-deployment"
		return c
	})

	workflows := client.Arango().PlatformV1().ArangoPlatformWorkflows(ns)

	mockWorkflowOperator(t, client, ns, validWorkflow, "chart", "chart-v2", "chart-v3")

	const (
		pending  = pbSchedulerV2.SchedulerV2ReleaseInfoStatus_SCHEDULER_V2_RELEASE_INFO_STATUS_PENDINGINSTALL
		deployed = pbSchedulerV2.SchedulerV2ReleaseInfoStatus_SCHEDULER_V2_RELEASE_INFO_STATUS_DEPLOYED
	)

	// reconcile does what the operator does once the release of the workflow is installed
	reconcile := func(t *testing.T, name string, version int) {
		require.EventuallyWithT(t, func(t *assert.CollectT) {
			wf, err := workflows.Get(ctx, name, meta.GetOptions{})
			require.NoError(t, err)

			wf.Status.Release = &platformApi.ArangoPlatformWorkflowStatusRelease{
				Name:    name,
				Version: version,
				Info: platformApi.ArangoPlatformWorkflowStatusReleaseInfo{
					Status: helmRelease.StatusDeployed,
				},
			}
			wf.Status.Conditions.Update(platformApi.ReadyCondition, true, "Ready", "Ready")

			_, err = workflows.UpdateStatus(ctx, wf, meta.UpdateOptions{})
			require.NoError(t, err)
		}, 10*time.Second, 50*time.Millisecond)
	}

	wait := func(wait bool) *pbSchedulerV2.SchedulerV2InstallV2RequestOptions {
		return &pbSchedulerV2.SchedulerV2InstallV2RequestOptions{Wait: util.NewType(wait)}
	}

	t.Run("InstallV2 without wait returns the pending release", func(t *testing.T) {
		for name, options := range map[string]*pbSchedulerV2.SchedulerV2InstallV2RequestOptions{
			"default": nil,
			"false":   wait(false),
		} {
			resp, err := scheduler.InstallV2(ctx, &pbSchedulerV2.SchedulerV2InstallV2Request{Name: name, Chart: "chart", Options: options})
			require.NoError(t, err)
			require.Equal(t, pending, resp.GetRelease().GetInfo().GetStatus())
			require.Equal(t, workflowPendingDescription, resp.GetRelease().GetInfo().GetDescription())
			require.Zero(t, resp.GetRelease().GetVersion())

			status, err := scheduler.Status(ctx, &pbSchedulerV2.SchedulerV2StatusRequest{Name: name})
			require.NoError(t, err)
			require.Equal(t, pending, status.GetRelease().GetInfo().GetStatus())
			require.Equal(t, workflowPendingDescription, status.GetRelease().GetInfo().GetDescription())

			list, err := scheduler.List(ctx, &pbSchedulerV2.SchedulerV2ListRequest{})
			require.NoError(t, err)
			require.Equal(t, pending, list.GetReleases()[name].GetInfo().GetStatus())
		}
	})

	t.Run("InstallV2 with wait returns once the workflow is ready", func(t *testing.T) {
		done := make(chan struct{})

		go func() {
			defer close(done)

			// The call is still waiting
			time.Sleep(workflowWaitInterval / 2)

			reconcile(t, "waited", 1)
		}()

		start := time.Now()

		resp, err := scheduler.InstallV2(ctx, &pbSchedulerV2.SchedulerV2InstallV2Request{Name: "waited", Chart: "chart", Options: wait(true)})
		require.NoError(t, err)

		<-done

		require.GreaterOrEqual(t, time.Since(start), workflowWaitInterval/2)
		require.Equal(t, deployed, resp.GetRelease().GetInfo().GetStatus())
		require.EqualValues(t, 1, resp.GetRelease().GetVersion())

		status, err := scheduler.Status(ctx, &pbSchedulerV2.SchedulerV2StatusRequest{Name: "waited"})
		require.NoError(t, err)
		require.Equal(t, deployed, status.GetRelease().GetInfo().GetStatus())
	})

	t.Run("InstallV2 with wait ends with the call", func(t *testing.T) {
		ctx, c := context.WithTimeout(ctx, 2*workflowWaitInterval)
		defer c()

		_, err := scheduler.InstallV2(ctx, &pbSchedulerV2.SchedulerV2InstallV2Request{Name: "never", Chart: "chart", Options: wait(true)})
		tgrpc.AsGRPCError(t, err).Code(t, codes.DeadlineExceeded)

		// The workflow stays
		_, err = workflows.Get(context.Background(), "never", meta.GetOptions{})
		require.NoError(t, err)
	})

	t.Run("InstallV2 with wait fails once the workflow is removed", func(t *testing.T) {
		done := make(chan struct{})

		go func() {
			defer close(done)

			require.EventuallyWithT(t, func(t *assert.CollectT) {
				require.NoError(t, workflows.Delete(ctx, "removed", meta.DeleteOptions{}))
			}, 10*time.Second, 50*time.Millisecond)
		}()

		_, err := scheduler.InstallV2(ctx, &pbSchedulerV2.SchedulerV2InstallV2Request{Name: "removed", Chart: "chart", Options: wait(true)})
		tgrpc.AsGRPCError(t, err).Code(t, codes.NotFound)

		<-done
	})

	t.Run("UpgradeV2 with wait waits for a workflow without a release", func(t *testing.T) {
		done := make(chan struct{})

		go func() {
			defer close(done)

			reconcile(t, "upgraded", 1)
		}()

		resp, err := scheduler.UpgradeV2(ctx, &pbSchedulerV2.SchedulerV2UpgradeV2Request{
			Name:    "upgraded",
			Chart:   "chart",
			Options: &pbSchedulerV2.SchedulerV2UpgradeV2RequestOptions{Wait: util.NewType(true)},
		})
		require.NoError(t, err)

		<-done

		require.Nil(t, resp.GetBefore())
		require.Equal(t, deployed, resp.GetAfter().GetInfo().GetStatus())
	})

	t.Run("UpgradeV2 with wait returns a workflow which has a release as it is", func(t *testing.T) {
		wf, err := workflows.Get(ctx, "upgraded", meta.GetOptions{})
		require.NoError(t, err)

		// The operator did not handle the new specification yet
		wf.Status.Conditions.Update(platformApi.ReadyCondition, false, "Pending", "Pending")

		_, err = workflows.UpdateStatus(ctx, wf, meta.UpdateOptions{})
		require.NoError(t, err)

		resp, err := scheduler.UpgradeV2(ctx, &pbSchedulerV2.SchedulerV2UpgradeV2Request{
			Name:    "upgraded",
			Chart:   "chart-v2",
			Options: &pbSchedulerV2.SchedulerV2UpgradeV2RequestOptions{Wait: util.NewType(true)},
		})
		require.NoError(t, err)

		require.Equal(t, deployed, resp.GetBefore().GetInfo().GetStatus())
		require.Equal(t, deployed, resp.GetAfter().GetInfo().GetStatus())
	})
}

func Test_Workflow_Configuration(t *testing.T) {
	*features.SchedulerV2Workflow().EnabledPointer() = true
	t.Cleanup(func() { features.SchedulerV2Workflow().Reset() })

	ctx, c := context.WithCancel(context.Background())
	defer c()

	scheduler, ns, client, _ := MockClient(t, ctx, func(c Configuration) Configuration {
		c.Deployment = "test-deployment"
		return c
	})

	workflows := client.Arango().PlatformV1().ArangoPlatformWorkflows(ns)

	// The operator finds the values of the workflow in the request
	const (
		valid        = `{"config":"valid"}`
		invalid      = `{"config":"invalid"}`
		unsupported  = `{"config":"unsupported"}`
		notValidated = `{"config":"notValidated"}`
		notInstalled = `{"config":"notInstalled"}`

		message        = "database name is required to install the service"
		installMessage = "install is forbidden"
	)

	mockWorkflowOperator(t, client, ns, func(wf *platformApi.ArangoPlatformWorkflow) (sharedApi.ConditionType, bool, string) {
		switch string(wf.Spec.Values) {
		case valid:
			return platformApi.ConfigurationValidCondition, true, "Configuration is valid"
		case invalid:
			return platformApi.ConfigurationValidCondition, false, message
		case unsupported:
			return platformApi.RequirementsFulfilledCondition, false, "Requirements not fulfilled"
		case notInstalled:
			return platformApi.InstalledCondition, false, installMessage
		default:
			return "", false, ""
		}
	}, "chart")

	install := func(ctx context.Context, name, chart, values string) error {
		_, err := scheduler.InstallV2(ctx, &pbSchedulerV2.SchedulerV2InstallV2Request{Name: name, Chart: chart, Values: [][]byte{[]byte(values)}})
		return err
	}

	upgrade := func(ctx context.Context, name, chart, values string) error {
		_, err := scheduler.UpgradeV2(ctx, &pbSchedulerV2.SchedulerV2UpgradeV2Request{Name: name, Chart: chart, Values: [][]byte{[]byte(values)}})
		return err
	}

	for call, run := range map[string]func(ctx context.Context, name, chart, values string) error{
		"InstallV2": install,
		"UpgradeV2": upgrade,
	} {
		t.Run(call, func(t *testing.T) {
			name := goStrings.ToLower(call)

			t.Run("A missing chart fails and creates no workflow", func(t *testing.T) {
				tgrpc.AsGRPCError(t, run(ctx, name, "missing", valid)).Code(t, codes.NotFound)

				_, err := workflows.Get(ctx, name, meta.GetOptions{})
				require.True(t, apiErrors.IsNotFound(err))
			})

			t.Run("The error of the chart is returned", func(t *testing.T) {
				err := run(ctx, name, "chart", invalid)
				tgrpc.AsGRPCError(t, err).Code(t, codes.Internal)
				require.ErrorContains(t, err, "Unable to run action: "+call+": "+message)

				// The workflow which the call created is removed
				_, err = workflows.Get(ctx, name, meta.GetOptions{})
				require.True(t, apiErrors.IsNotFound(err))
			})

			t.Run("The error of the previous request is not returned", func(t *testing.T) {
				require.NoError(t, run(ctx, name, "chart", valid))
			})

			t.Run("The success of the previous request is not returned", func(t *testing.T) {
				ctx, c := context.WithTimeout(ctx, 2*workflowWaitInterval)
				defer c()

				tgrpc.AsGRPCError(t, run(ctx, name, "chart", notValidated)).Code(t, codes.DeadlineExceeded)
			})

			t.Run("Does not wait if the requirements of the chart are not fulfilled", func(t *testing.T) {
				require.NoError(t, run(ctx, name, "chart", unsupported))
			})

			t.Run("The workflow which existed before the failed call stays as it was", func(t *testing.T) {
				tgrpc.AsGRPCError(t, run(ctx, name, "chart", invalid)).Code(t, codes.Internal)

				wf, err := workflows.Get(ctx, name, meta.GetOptions{})
				require.NoError(t, err)
				require.Nil(t, wf.DeletionTimestamp)

				// The refused values are not left in the workflow, where the operator would check them again
				require.Equal(t, unsupported, string(wf.Spec.Values))
			})

			t.Run("The workflow stays if the call ends", func(t *testing.T) {
				callCtx, c := context.WithTimeout(ctx, workflowWaitInterval/2)
				defer c()

				tgrpc.AsGRPCError(t, run(callCtx, name+"-ended", "chart", notValidated)).Code(t, codes.DeadlineExceeded)

				_, err := workflows.Get(ctx, name+"-ended", meta.GetOptions{})
				require.NoError(t, err)
			})
		})
	}
	t.Run("The error of the install", func(t *testing.T) {
		run := func(name string, wait bool) error {
			_, err := scheduler.InstallV2(ctx, &pbSchedulerV2.SchedulerV2InstallV2Request{
				Name:    name,
				Chart:   "chart",
				Values:  [][]byte{[]byte(notInstalled)},
				Options: &pbSchedulerV2.SchedulerV2InstallV2RequestOptions{Wait: util.NewType(wait)},
			})
			return err
		}

		t.Run("Is returned with wait, and the workflow is removed", func(t *testing.T) {
			err := run("waited", true)
			tgrpc.AsGRPCError(t, err).Code(t, codes.Internal)
			require.ErrorContains(t, err, "Unable to run action: InstallV2: "+installMessage)

			_, err = workflows.Get(ctx, "waited", meta.GetOptions{})
			require.True(t, apiErrors.IsNotFound(err))
		})

		t.Run("Is not awaited without wait", func(t *testing.T) {
			require.NoError(t, run("not-waited", false))

			_, err := workflows.Get(ctx, "not-waited", meta.GetOptions{})
			require.NoError(t, err)
		})
	})
	// The operator can install the release before the sidecar reads the workflow for the first time
	t.Run("With wait the workflow is ready once the call returns, also if the release is already there", func(t *testing.T) {
		const name = "installed"

		done := make(chan error, 1)
		go func() {
			_, err := scheduler.InstallV2(ctx, &pbSchedulerV2.SchedulerV2InstallV2Request{
				Name:    name,
				Chart:   "chart",
				Values:  [][]byte{[]byte(notValidated)},
				Options: &pbSchedulerV2.SchedulerV2InstallV2RequestOptions{Wait: util.NewType(true)},
			})
			done <- err
		}()

		update := func(mod func(status *platformApi.ArangoPlatformWorkflowStatus, revision *int64)) {
			var wf *platformApi.ArangoPlatformWorkflow
			require.Eventually(t, func() bool {
				var err error
				wf, err = workflows.Get(ctx, name, meta.GetOptions{})
				return err == nil
			}, 5*time.Second, 10*time.Millisecond)

			mod(&wf.Status, util.NewType(wf.Generation))
			_, err := workflows.UpdateStatus(ctx, wf, meta.UpdateOptions{})
			require.NoError(t, err)
		}

		update(func(status *platformApi.ArangoPlatformWorkflowStatus, revision *int64) {
			status.Conditions.UpdateWithRevision(platformApi.ConfigurationValidCondition, true, "Configuration is valid", "Configuration is valid", revision)
			status.Release = &platformApi.ArangoPlatformWorkflowStatusRelease{Name: name, Version: 1}
		})

		select {
		case err := <-done:
			require.Failf(t, "The call returned before the workflow is ready", "error: %v", err)
		case <-time.After(3 * workflowWaitInterval):
		}

		update(func(status *platformApi.ArangoPlatformWorkflowStatus, _ *int64) {
			status.Conditions.Update(platformApi.ReadyCondition, true, "Ready", "Ready")
		})

		select {
		case err := <-done:
			require.NoError(t, err)
		case <-time.After(5 * workflowWaitInterval):
			require.Fail(t, "The call did not return")
		}
	})
}

func Test_Workflow_Uninstall(t *testing.T) {
	*features.SchedulerV2Workflow().EnabledPointer() = true
	t.Cleanup(func() { features.SchedulerV2Workflow().Reset() })

	ctx, c := context.WithCancel(context.Background())
	defer c()

	scheduler, ns, client, _ := MockClient(t, ctx, func(c Configuration) Configuration {
		c.Deployment = "test-deployment"
		return c
	})

	workflows := client.Arango().PlatformV1().ArangoPlatformWorkflows(ns)

	mockWorkflowOperator(t, client, ns, validWorkflow, "chart", "chart-v2", "chart-v3")

	const (
		uninstalling = pbSchedulerV2.SchedulerV2ReleaseInfoStatus_SCHEDULER_V2_RELEASE_INFO_STATUS_UNINSTALLING
		uninstalled  = pbSchedulerV2.SchedulerV2ReleaseInfoStatus_SCHEDULER_V2_RELEASE_INFO_STATUS_UNINSTALLED
	)

	// As with the finalizer of the operator, a removed workflow stays until its release is uninstalled
	resource := platformApi.SchemeGroupVersion.WithResource(platform.ArangoPlatformWorkflowResourcePlural)
	tracker := client.Arango().(*versionedFake.Clientset).Tracker()

	client.Arango().(*versionedFake.Clientset).PrependReactor("delete", platform.ArangoPlatformWorkflowResourcePlural,
		func(action k8sTesting.Action) (bool, runtime.Object, error) {
			name := action.(k8sTesting.DeleteAction).GetName()

			obj, err := tracker.Get(resource, ns, name)
			if err != nil {
				return true, nil, err
			}

			wf := obj.(*platformApi.ArangoPlatformWorkflow).DeepCopy()
			if wf.DeletionTimestamp == nil {
				wf.DeletionTimestamp = util.NewType(meta.Now())
			}

			return true, nil, tracker.Update(resource, wf, ns)
		})

	// uninstall does what the operator does once the release of the removed workflow is uninstalled
	uninstall := func(t *testing.T, name string) {
		require.EventuallyWithT(t, func(t *assert.CollectT) {
			wf, err := workflows.Get(ctx, name, meta.GetOptions{})
			require.NoError(t, err)
			require.NotNil(t, wf.GetDeletionTimestamp())

			require.NoError(t, tracker.Delete(resource, ns, name))
		}, 10*time.Second, 50*time.Millisecond)
	}

	// install creates the workflow of a release the operator did install
	install := func(t *testing.T, name string) {
		_, err := scheduler.InstallV2(ctx, &pbSchedulerV2.SchedulerV2InstallV2Request{
			Name:    name,
			Chart:   "chart",
			Options: &pbSchedulerV2.SchedulerV2InstallV2RequestOptions{Labels: map[string]string{"environment": "dev"}},
		})
		require.NoError(t, err)

		wf, err := workflows.Get(ctx, name, meta.GetOptions{})
		require.NoError(t, err)

		wf.Status.Release = &platformApi.ArangoPlatformWorkflowStatusRelease{
			Name:    name,
			Version: 3,
			Info:    platformApi.ArangoPlatformWorkflowStatusReleaseInfo{Status: helmRelease.StatusDeployed},
		}

		_, err = workflows.UpdateStatus(ctx, wf, meta.UpdateOptions{})
		require.NoError(t, err)
	}

	wait := func(wait bool) *pbSchedulerV2.SchedulerV2UninstallRequestOptions {
		return &pbSchedulerV2.SchedulerV2UninstallRequestOptions{Wait: util.NewType(wait)}
	}

	t.Run("Without wait returns the release which is being uninstalled", func(t *testing.T) {
		install(t, "scheduled")

		resp, err := scheduler.Uninstall(ctx, &pbSchedulerV2.SchedulerV2UninstallRequest{Name: "scheduled", Options: wait(false)})
		require.NoError(t, err)

		require.Equal(t, "Release deletion scheduled", resp.GetInfo())
		require.Equal(t, "scheduled", resp.GetRelease().GetName())
		require.EqualValues(t, 3, resp.GetRelease().GetVersion())
		require.Equal(t, "dev", resp.GetRelease().GetLabels()["environment"])
		require.Equal(t, uninstalling, resp.GetRelease().GetInfo().GetStatus())
		require.Equal(t, "Deletion in progress", resp.GetRelease().GetInfo().GetDescription())
		require.NotNil(t, resp.GetRelease().GetInfo().GetDeleted())

		// The workflow is still there, and is reported as being uninstalled
		status, err := scheduler.Status(ctx, &pbSchedulerV2.SchedulerV2StatusRequest{Name: "scheduled"})
		require.NoError(t, err)
		require.Equal(t, uninstalling, status.GetRelease().GetInfo().GetStatus())
		require.NotNil(t, status.GetRelease().GetInfo().GetDeleted())

		list, err := scheduler.List(ctx, &pbSchedulerV2.SchedulerV2ListRequest{})
		require.NoError(t, err)
		require.NotContains(t, list.GetReleases(), "scheduled")

		uninstall(t, "scheduled")

		_, err = scheduler.Status(ctx, &pbSchedulerV2.SchedulerV2StatusRequest{Name: "scheduled"})
		tgrpc.AsGRPCError(t, err).Code(t, codes.NotFound)
	})

	t.Run("Waits by default and returns the uninstalled release", func(t *testing.T) {
		for name, options := range map[string]*pbSchedulerV2.SchedulerV2UninstallRequestOptions{
			"default": nil,
			"empty":   {},
			"true":    wait(true),
		} {
			install(t, name)

			done := make(chan struct{})

			go func() {
				defer close(done)

				// The call is still waiting
				time.Sleep(workflowWaitInterval / 2)

				uninstall(t, name)
			}()

			start := time.Now()

			resp, err := scheduler.Uninstall(ctx, &pbSchedulerV2.SchedulerV2UninstallRequest{Name: name, Options: options})
			require.NoError(t, err)

			<-done

			require.GreaterOrEqual(t, time.Since(start), workflowWaitInterval/2)
			require.Empty(t, resp.GetInfo())
			require.Equal(t, name, resp.GetRelease().GetName())
			require.EqualValues(t, 3, resp.GetRelease().GetVersion())
			require.Equal(t, uninstalled, resp.GetRelease().GetInfo().GetStatus())
			require.Equal(t, "Uninstallation complete", resp.GetRelease().GetInfo().GetDescription())
			require.NotNil(t, resp.GetRelease().GetInfo().GetDeleted())

			_, err = workflows.Get(ctx, name, meta.GetOptions{})
			require.True(t, apiErrors.IsNotFound(err))
		}
	})

	t.Run("The wait ends with the call", func(t *testing.T) {
		install(t, "never")

		ctx, c := context.WithTimeout(ctx, 2*workflowWaitInterval)
		defer c()

		_, err := scheduler.Uninstall(ctx, &pbSchedulerV2.SchedulerV2UninstallRequest{Name: "never"})
		tgrpc.AsGRPCError(t, err).Code(t, codes.DeadlineExceeded)

		// The removal of the workflow goes on
		wf, err := workflows.Get(context.Background(), "never", meta.GetOptions{})
		require.NoError(t, err)
		require.NotNil(t, wf.GetDeletionTimestamp())
	})

	t.Run("A workflow of another deployment is NotFound and stays", func(t *testing.T) {
		_, err := workflows.Create(ctx, &platformApi.ArangoPlatformWorkflow{
			ObjectMeta: meta.ObjectMeta{
				Name:      "other",
				Namespace: ns,
				Labels:    map[string]string{utilConstants.LabelArangoDBDeploymentName: "other-deployment"},
			},
			Spec: platformApi.ArangoPlatformWorkflowSpec{Chart: &sharedApi.Object{Name: "chart"}},
		}, meta.CreateOptions{})
		require.NoError(t, err)

		_, err = scheduler.Uninstall(ctx, &pbSchedulerV2.SchedulerV2UninstallRequest{Name: "other"})
		tgrpc.AsGRPCError(t, err).Code(t, codes.NotFound)

		wf, err := workflows.Get(ctx, "other", meta.GetOptions{})
		require.NoError(t, err)
		require.Nil(t, wf.GetDeletionTimestamp())
	})

	t.Run("A discovered workflow is removed as the others, the operator uninstalls its release", func(t *testing.T) {
		_, err := workflows.Create(ctx, &platformApi.ArangoPlatformWorkflow{
			ObjectMeta: meta.ObjectMeta{
				Name:      "discovered",
				Namespace: ns,
				Labels:    map[string]string{utilConstants.LabelArangoDBDeploymentName: "test-deployment"},
			},
			Status: platformApi.ArangoPlatformWorkflowStatus{
				Release: &platformApi.ArangoPlatformWorkflowStatusRelease{
					Name:    "discovered",
					Version: 1,
					Info:    platformApi.ArangoPlatformWorkflowStatusReleaseInfo{Status: helmRelease.StatusDeployed},
				},
			},
		}, meta.CreateOptions{})
		require.NoError(t, err)

		// Without a chart, the workflow is reported as being uninstalled as well
		resp, err := scheduler.Uninstall(ctx, &pbSchedulerV2.SchedulerV2UninstallRequest{Name: "discovered", Options: wait(false)})
		require.NoError(t, err)
		require.Equal(t, "Release deletion scheduled", resp.GetInfo())
		require.Equal(t, uninstalling, resp.GetRelease().GetInfo().GetStatus())

		status, err := scheduler.Status(ctx, &pbSchedulerV2.SchedulerV2StatusRequest{Name: "discovered"})
		require.NoError(t, err)
		require.Equal(t, uninstalling, status.GetRelease().GetInfo().GetStatus())

		done := make(chan struct{})

		go func() {
			defer close(done)

			uninstall(t, "discovered")
		}()

		// The removal goes on, the call waits for it
		resp, err = scheduler.Uninstall(ctx, &pbSchedulerV2.SchedulerV2UninstallRequest{Name: "discovered"})
		require.NoError(t, err)

		<-done

		require.Empty(t, resp.GetInfo())
		require.Equal(t, uninstalled, resp.GetRelease().GetInfo().GetStatus())
	})
}

func Test_Workflow_Permissions(t *testing.T) {
	ctx, c := context.WithCancel(context.Background())
	defer c()

	// newImpl builds a sidecar whose SelfSubjectAccessReviews are answered with the given allow decision.
	newImpl := func(t *testing.T, allowed bool) *implementation {
		client := kclient.NewFakeClient()
		client.Kubernetes().(*kubernetesFake.Clientset).PrependReactor("create", "selfsubjectaccessreviews",
			func(action k8sTesting.Action) (bool, runtime.Object, error) {
				return true, &authorizationApi.SelfSubjectAccessReview{
					Status: authorizationApi.SubjectAccessReviewStatus{Allowed: allowed},
				}, nil
			})

		i, err := newInternal(client, nil, NewConfiguration().With(func(c Configuration) Configuration {
			c.Deployment = "test-deployment"
			c.Namespace = tests.FakeNamespace
			return c
		}))
		require.NoError(t, err)
		return i
	}

	t.Run("Denied when the ServiceAccount cannot manage workflows", func(t *testing.T) {
		err := newImpl(t, false).checkWorkflowPermissions(ctx)
		require.Error(t, err)
		require.Contains(t, err.Error(), "not allowed")
		// The error lists the verbs the sidecar needs.
		for _, verb := range workflowRequiredVerbs {
			require.Contains(t, err.Error(), verb)
		}
	})

	t.Run("Allowed when the ServiceAccount can manage workflows", func(t *testing.T) {
		require.NoError(t, newImpl(t, true).checkWorkflowPermissions(ctx))
	})
}

// Test_Workflow_Apply checks which workflows InstallV2 and UpgradeV2 change, and how they fail
func Test_Workflow_Apply(t *testing.T) {
	*features.SchedulerV2Workflow().EnabledPointer() = true
	t.Cleanup(func() { features.SchedulerV2Workflow().Reset() })

	ctx, c := context.WithCancel(context.Background())
	defer c()

	scheduler, ns, client, _ := MockClient(t, ctx, func(c Configuration) Configuration {
		c.Deployment = "test-deployment"
		return c
	})

	workflows := client.Arango().PlatformV1().ArangoPlatformWorkflows(ns)

	const (
		valid   = `{"config":"valid"}`
		invalid = `{"config":"invalid"}`

		message = "database name is required to install the service"
	)

	mockWorkflowOperator(t, client, ns, func(wf *platformApi.ArangoPlatformWorkflow) (sharedApi.ConditionType, bool, string) {
		if string(wf.Spec.Values) == invalid {
			return platformApi.ConfigurationValidCondition, false, message
		}

		return platformApi.ConfigurationValidCondition, true, "Configuration is valid"
	}, "chart")

	resource := platformApi.SchemeGroupVersion.WithResource(platform.ArangoPlatformWorkflowResourcePlural)
	fake := client.Arango().(*versionedFake.Clientset)

	// failures are the errors of the next calls of a verb to the workflows. A call without an error is passed.
	var lock sync.Mutex
	failures := map[string][]func(action k8sTesting.Action) error{}

	fake.PrependReactor("*", platform.ArangoPlatformWorkflowResourcePlural, func(action k8sTesting.Action) (bool, runtime.Object, error) {
		lock.Lock()
		defer lock.Unlock()

		next := failures[action.GetVerb()]
		if len(next) == 0 {
			return false, nil, nil
		}

		failures[action.GetVerb()] = next[1:]

		if next[0] == nil {
			return false, nil, nil
		}

		if err := next[0](action); err != nil {
			return true, nil, err
		}

		return false, nil, nil
	})

	fail := func(verb string, errs ...error) {
		lock.Lock()
		defer lock.Unlock()

		failures[verb] = nil
		for _, err := range errs {
			if err == nil {
				failures[verb] = append(failures[verb], nil)
				continue
			}

			failures[verb] = append(failures[verb], func(k8sTesting.Action) error { return err })
		}
	}

	type call func(ctx context.Context, name, values string, labels map[string]string) error

	for name, run := range map[string]call{
		"InstallV2": func(ctx context.Context, name, values string, labels map[string]string) error {
			_, err := scheduler.InstallV2(ctx, &pbSchedulerV2.SchedulerV2InstallV2Request{
				Name:    name,
				Chart:   "chart",
				Values:  [][]byte{[]byte(values)},
				Options: &pbSchedulerV2.SchedulerV2InstallV2RequestOptions{Labels: labels},
			})
			return err
		},
		"UpgradeV2": func(ctx context.Context, name, values string, labels map[string]string) error {
			_, err := scheduler.UpgradeV2(ctx, &pbSchedulerV2.SchedulerV2UpgradeV2Request{
				Name:    name,
				Chart:   "chart",
				Values:  [][]byte{[]byte(values)},
				Options: &pbSchedulerV2.SchedulerV2UpgradeV2RequestOptions{Labels: labels},
			})
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			name := goStrings.ToLower(name)

			// unchanged asserts that the call did not change the workflow which was created without a chart
			unchanged := func(t *testing.T, name string, labels map[string]string) {
				wf, err := workflows.Get(ctx, name, meta.GetOptions{})
				require.NoError(t, err)
				require.Nil(t, wf.Spec.Chart)
				require.Equal(t, labels, wf.GetLabels())
			}

			for suffix, labels := range map[string]map[string]string{
				"-other":     {utilConstants.LabelArangoDBDeploymentName: "other-deployment"},
				"-unmanaged": nil,
			} {
				t.Run("The workflow of another deployment is not changed"+suffix, func(t *testing.T) {
					_, err := workflows.Create(ctx, &platformApi.ArangoPlatformWorkflow{
						ObjectMeta: meta.ObjectMeta{Name: name + suffix, Namespace: ns, Labels: labels},
					}, meta.CreateOptions{})
					require.NoError(t, err)

					tgrpc.AsGRPCError(t, run(ctx, name+suffix, valid, map[string]string{"team": "a"})).Code(t, codes.AlreadyExists)

					unchanged(t, name+suffix, labels)
				})
			}

			t.Run("The workflow which is being removed is not changed", func(t *testing.T) {
				labels := map[string]string{utilConstants.LabelArangoDBDeploymentName: "test-deployment"}

				_, err := workflows.Create(ctx, &platformApi.ArangoPlatformWorkflow{
					ObjectMeta: meta.ObjectMeta{
						Name:              name + "-removed",
						Namespace:         ns,
						Labels:            labels,
						DeletionTimestamp: util.NewType(meta.Now()),
						Finalizers:        []string{platformApi.FinalizerArangoPlatformWorkflowRelease},
					},
				}, meta.CreateOptions{})
				require.NoError(t, err)

				err = run(ctx, name+"-removed", valid, map[string]string{"team": "a"})
				tgrpc.AsGRPCError(t, err).Code(t, codes.FailedPrecondition)
				require.ErrorContains(t, err, "is being uninstalled")

				unchanged(t, name+"-removed", labels)
			})

			installed := map[string]string{utilConstants.LabelArangoDBDeploymentName: "test-deployment", "team": "a"}

			t.Run("The labels of the request do not change the deployment", func(t *testing.T) {
				require.NoError(t, run(ctx, name, valid, map[string]string{utilConstants.LabelArangoDBDeploymentName: "other-deployment", "team": "a"}))

				wf, err := workflows.Get(ctx, name, meta.GetOptions{})
				require.NoError(t, err)
				require.Equal(t, installed, wf.GetLabels())
			})

			t.Run("The refused call does not change the workflow", func(t *testing.T) {
				err := run(ctx, name, invalid, map[string]string{"team": "b", "tier": "x"})
				tgrpc.AsGRPCError(t, err).Code(t, codes.Internal)
				require.ErrorContains(t, err, message)

				wf, err := workflows.Get(ctx, name, meta.GetOptions{})
				require.NoError(t, err)
				require.Equal(t, valid, string(wf.Spec.Values))
				require.Equal(t, installed, wf.GetLabels())

				status, err := scheduler.Status(ctx, &pbSchedulerV2.SchedulerV2StatusRequest{Name: name})
				require.NoError(t, err)
				require.Equal(t, installed, status.GetRelease().GetLabels())
			})

			t.Run("The update is repeated if the workflow was changed meanwhile", func(t *testing.T) {
				fail("update", apiErrors.NewConflict(resource.GroupResource(), name, nil))

				require.NoError(t, run(ctx, name, valid, map[string]string{"team": "c"}))

				wf, err := workflows.Get(ctx, name, meta.GetOptions{})
				require.NoError(t, err)
				require.Equal(t, "c", wf.GetLabels()["team"])
			})

			t.Run("The workflow which another call created meanwhile is updated", func(t *testing.T) {
				lock.Lock()
				failures["create"] = []func(action k8sTesting.Action) error{func(action k8sTesting.Action) error {
					wf := action.(k8sTesting.CreateAction).GetObject().(*platformApi.ArangoPlatformWorkflow).DeepCopy()
					wf.Spec.Values = nil

					require.NoError(t, fake.Tracker().Create(resource, wf, ns))

					return apiErrors.NewAlreadyExists(resource.GroupResource(), wf.GetName())
				}}
				lock.Unlock()

				require.NoError(t, run(ctx, name+"-parallel", valid, nil))

				wf, err := workflows.Get(ctx, name+"-parallel", meta.GetOptions{})
				require.NoError(t, err)
				require.Equal(t, valid, string(wf.Spec.Values))
			})

			t.Run("The error of the API server is returned with its code", func(t *testing.T) {
				fail("get", apiErrors.NewForbidden(resource.GroupResource(), name, nil))
				tgrpc.AsGRPCError(t, run(ctx, name, valid, nil)).Code(t, codes.PermissionDenied)

				fail("create", apiErrors.NewBadRequest("invalid name"))
				tgrpc.AsGRPCError(t, run(ctx, name+"-invalid", valid, nil)).Code(t, codes.InvalidArgument)
			})

			t.Run("The call does not fail if the workflow can not be read once", func(t *testing.T) {
				// The first read is the one before the workflow is created
				fail("get", nil, apiErrors.NewInternalError(errors.Errorf("etcd is not available")))

				require.NoError(t, run(ctx, name+"-read", valid, nil))

				_, err := workflows.Get(ctx, name+"-read", meta.GetOptions{})
				require.NoError(t, err)
			})

			t.Run("The workflow stays if it is not allowed to read it", func(t *testing.T) {
				fail("get", nil, apiErrors.NewForbidden(resource.GroupResource(), name, nil))

				tgrpc.AsGRPCError(t, run(ctx, name+"-forbidden", valid, nil)).Code(t, codes.PermissionDenied)

				// The operator may still install the release, so the workflow is not removed
				_, err := workflows.Get(ctx, name+"-forbidden", meta.GetOptions{})
				require.NoError(t, err)
			})
		})
	}
}

// Test_Workflow_Overlap checks the calls for one release which overlap: the call which created the workflow does not remove
// it if a later call changed it, as the refusal of the later call is not the one of its own request.
func Test_Workflow_Overlap(t *testing.T) {
	*features.SchedulerV2Workflow().EnabledPointer() = true
	t.Cleanup(func() { features.SchedulerV2Workflow().Reset() })

	ctx, c := context.WithCancel(context.Background())
	defer c()

	scheduler, ns, client, _ := MockClient(t, ctx, func(c Configuration) Configuration {
		c.Deployment = "test-deployment"
		return c
	})

	workflows := client.Arango().PlatformV1().ArangoPlatformWorkflows(ns)

	const (
		valid   = `{"config":"valid"}`
		invalid = `{"config":"invalid"}`
	)

	mockWorkflowOperator(t, client, ns, func(wf *platformApi.ArangoPlatformWorkflow) (sharedApi.ConditionType, bool, string) {
		if string(wf.Spec.Values) == invalid {
			return platformApi.ConfigurationValidCondition, false, "database name is required to install the service"
		}

		return platformApi.ConfigurationValidCondition, true, "Configuration is valid"
	}, "chart")

	// The preconditions of the deletes of the workflows
	var lock sync.Mutex
	var deletes []*meta.Preconditions

	client.Arango().(*versionedFake.Clientset).PrependReactor("delete", platform.ArangoPlatformWorkflowResourcePlural, func(action k8sTesting.Action) (bool, runtime.Object, error) {
		lock.Lock()
		defer lock.Unlock()

		deletes = append(deletes, action.(k8sTesting.DeleteActionImpl).DeleteOptions.Preconditions)

		return false, nil, nil
	})

	t.Run("The workflow which a later call changed is not removed", func(t *testing.T) {
		var wg sync.WaitGroup
		var installErr, upgradeErr error

		wg.Add(2)

		go func() {
			defer wg.Done()

			_, installErr = scheduler.InstallV2(ctx, &pbSchedulerV2.SchedulerV2InstallV2Request{Name: "app", Chart: "chart", Values: [][]byte{[]byte(valid)}})
		}()

		// The install has created the workflow, and waits for the operator
		require.Eventually(t, func() bool {
			_, err := workflows.Get(ctx, "app", meta.GetOptions{})
			return err == nil
		}, 5*time.Second, 10*time.Millisecond)

		go func() {
			defer wg.Done()

			_, upgradeErr = scheduler.UpgradeV2(ctx, &pbSchedulerV2.SchedulerV2UpgradeV2Request{Name: "app", Chart: "chart", Values: [][]byte{[]byte(invalid)}})
		}()

		wg.Wait()

		// The upgrade is refused
		tgrpc.AsGRPCError(t, upgradeErr).Code(t, codes.Internal)

		// The install read the refusal of the upgrade, which is not a reason to remove the workflow it created
		wf, err := workflows.Get(ctx, "app", meta.GetOptions{})
		require.NoError(t, err, "install: %v", installErr)
		require.Nil(t, wf.GetDeletionTimestamp())
		require.Equal(t, valid, string(wf.Spec.Values))
		require.Empty(t, deletes)
	})

	t.Run("The refused workflow is removed with the resource version it was checked with", func(t *testing.T) {
		_, err := scheduler.InstallV2(ctx, &pbSchedulerV2.SchedulerV2InstallV2Request{Name: "refused", Chart: "chart", Values: [][]byte{[]byte(invalid)}})
		tgrpc.AsGRPCError(t, err).Code(t, codes.Internal)

		_, err = workflows.Get(ctx, "refused", meta.GetOptions{})
		require.True(t, apiErrors.IsNotFound(err))

		require.Len(t, deletes, 1)
		require.NotNil(t, deletes[0])
		require.NotNil(t, deletes[0].UID)
		require.NotNil(t, deletes[0].ResourceVersion)
	})
}
