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

package workflow

import (
	"context"
	"strconv"
	goStrings "strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"helm.sh/helm/v3/pkg/action"
	helmRelease "helm.sh/helm/v3/pkg/release"
	apiErrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoTesting "k8s.io/client-go/testing"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	platformApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1"
	sharedApi "github.com/arangodb/kube-arangodb/pkg/apis/shared/v1"
	fakeClientSet "github.com/arangodb/kube-arangodb/pkg/generated/clientset/versioned/fake"
	platform "github.com/arangodb/kube-arangodb/pkg/handlers/platform"
	operator "github.com/arangodb/kube-arangodb/pkg/operatorV2"
	"github.com/arangodb/kube-arangodb/pkg/operatorV2/event"
	"github.com/arangodb/kube-arangodb/pkg/operatorV2/operation"
	platformLabels "github.com/arangodb/kube-arangodb/pkg/platform/labels"
	"github.com/arangodb/kube-arangodb/pkg/util"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/helm"
	"github.com/arangodb/kube-arangodb/pkg/util/kclient"
)

// helmDryRun is a Helm client which returns the given error from the install, and keeps its options
type helmDryRun struct {
	helm.Client

	release *helm.Release
	err     error

	runs    int
	install action.Install
	values  helm.Values
}

func (h *helmDryRun) Status(context.Context, string, ...util.Mod[action.Status]) (*helm.Release, error) {
	return h.release, nil
}

func (h *helmDryRun) Install(_ context.Context, _ helm.Chart, values helm.Values, mods ...util.Mod[action.Install]) (*helm.Release, error) {
	h.runs++
	h.install = action.Install{}
	h.values = values

	util.ApplyMods(&h.install, mods...)

	return nil, h.err
}

func Test_HandleConfiguration(t *testing.T) {
	c := &helmDryRun{}
	h := &handler{helm: c}

	extension := &platformApi.ArangoPlatformWorkflow{
		ObjectMeta: meta.ObjectMeta{Name: "app", Namespace: "test", Generation: 1},
		Spec:       platformApi.ArangoPlatformWorkflowSpec{Values: sharedApi.Any(`{"a":"b"}`)},
	}

	depl := &api.ArangoDeployment{ObjectMeta: meta.ObjectMeta{Name: "deployment", Namespace: "test"}}

	status := &platformApi.ArangoPlatformWorkflowStatus{
		ChartInfo: &platformApi.ChartStatusInfo{Definition: sharedApi.Data("chart"), Checksum: "chart-1"},
	}

	// elapse moves the last check of the configuration to the past
	elapse := func(d time.Duration) {
		id := status.Conditions.Index(platformApi.ConfigurationValidCondition)
		status.Conditions[id].LastUpdateTime = meta.NewTime(time.Now().Add(-d))
	}

	run := func(t *testing.T, executed, changed bool) sharedApi.Condition {
		runs := c.runs

		got, err := h.HandleConfiguration(t.Context(), operation.Item{}, extension, status, depl, nil)
		require.Equal(t, changed, got)
		if changed {
			require.True(t, operator.IsReconcile(err))
		} else if status.Conditions.IsTrue(platformApi.ConfigurationValidCondition) {
			require.NoError(t, err)
		} else {
			// The release is not installed or upgraded
			require.True(t, operator.IsStop(err))
		}

		if executed {
			require.Equal(t, runs+1, c.runs)
		} else {
			require.Equal(t, runs, c.runs)
		}

		// Never changes the cluster
		require.True(t, c.install.DryRun)
		require.Equal(t, "app", c.install.ReleaseName)
		require.Equal(t, "test", c.install.Namespace)

		values, err := requestedValues(extension, status, depl)
		require.NoError(t, err)
		require.JSONEq(t, string(values), string(c.values))

		condition, ok := status.Conditions.Get(platformApi.ConfigurationValidCondition)
		require.True(t, ok)
		require.Equal(t, util.SHA256FromStringArray(status.ChartInfo.Checksum, values.SHA256()), condition.Hash)
		require.NotNil(t, condition.Revision)
		require.Equal(t, extension.GetGeneration(), *condition.Revision)
		return condition
	}

	t.Run("Invalid", func(t *testing.T) {
		c.err = errors.Errorf("chart:\n- a is required\n- b is required")

		condition := run(t, true, true)
		require.False(t, condition.IsTrue())
		require.Equal(t, c.err.Error(), condition.Message)
		require.False(t, c.install.IsUpgrade)
	})

	t.Run("Invalid, not checked again within the interval", func(t *testing.T) {
		elapse(retryInterval - 5*time.Second)

		require.False(t, run(t, false, false).IsTrue())
	})

	t.Run("Invalid, same error after the interval", func(t *testing.T) {
		elapse(retryInterval)

		// The next interval starts
		require.False(t, run(t, true, true).IsTrue())
		require.False(t, run(t, false, false).IsTrue())
	})

	t.Run("Invalid, same error in another order keeps the message", func(t *testing.T) {
		message := c.err.Error()
		c.err = errors.Errorf("chart:\n- b is required\n- a is required")
		elapse(retryInterval)

		require.Equal(t, message, run(t, true, true).Message)
	})

	t.Run("Invalid, another error after the interval", func(t *testing.T) {
		c.err = errors.Errorf("chart:\n- b is required")
		elapse(retryInterval)

		require.Equal(t, c.err.Error(), run(t, true, true).Message)
	})

	t.Run("Invalid, same error with other values", func(t *testing.T) {
		extension.Spec.Values = sharedApi.Any(`{"a":"c"}`)

		require.False(t, run(t, true, true).IsTrue())
	})

	t.Run("Invalid, same error in another revision", func(t *testing.T) {
		extension.Generation = 2

		require.False(t, run(t, true, true).IsTrue())
	})

	t.Run("Valid, nothing changed since the error", func(t *testing.T) {
		c.err = nil
		elapse(retryInterval)

		require.True(t, run(t, true, true).IsTrue())
	})

	t.Run("Valid, nothing changed", func(t *testing.T) {
		require.True(t, run(t, false, false).IsTrue())
	})

	t.Run("Valid, another revision with the same values", func(t *testing.T) {
		extension.Generation = 3

		require.True(t, run(t, false, true).IsTrue())
	})

	t.Run("Valid, values changed", func(t *testing.T) {
		extension.Spec.Values = sharedApi.Any(`{"a":"d"}`)

		require.True(t, run(t, true, true).IsTrue())
	})

	t.Run("Invalid, chart changed", func(t *testing.T) {
		c.err = errors.Errorf("a is required")
		status.ChartInfo.Checksum = "chart-2"

		require.False(t, run(t, true, true).IsTrue())
	})

	t.Run("Existing release which does not belong to the workflow", func(t *testing.T) {
		c.err = nil
		c.release = &helm.Release{Name: "app"}
		elapse(retryInterval)

		condition := run(t, false, true)
		require.False(t, condition.IsTrue())
		require.Contains(t, condition.Message, "cannot re-use a name that is still in use")
	})

	t.Run("Existing release is rendered as an upgrade", func(t *testing.T) {
		c.err = nil
		c.release = &helm.Release{Name: "app"}
		status.Release = &platformApi.ArangoPlatformWorkflowStatusRelease{Name: "app"}
		elapse(retryInterval)

		require.True(t, run(t, true, true).IsTrue())
		require.True(t, c.install.IsUpgrade)
	})
}

// helmInstalls is a Helm client which fails without the database value, and counts the dry runs, installs and upgrades
type helmInstalls struct {
	helm.Client

	dryRuns, installs, upgrades, uninstalls, rollbacks int

	// err is returned by the install and the upgrade, but not by the dry run
	err error

	// dryRunErr is returned by the dry run
	dryRunErr error

	// cleanupErr is returned by the uninstall and the rollback
	cleanupErr error

	// concurrent is installed by someone else during the install
	concurrent *helm.Release

	// onStatus is called when the release is read
	onStatus func()

	release *helm.Release

	// deployed is the last deployed revision of the release, if the current one is not deployed
	deployed *helm.Release

	// rollbackVersions are the revisions the release was rolled back to
	rollbackVersions []int
}

// lastDeployed returns the last deployed revision of the release. As Helm does, it is kept if an upgrade fails.
func (h *helmInstalls) lastDeployed() *helm.Release {
	if h.release == nil {
		return nil
	}

	if h.release.Info.Status == helmRelease.StatusDeployed {
		return h.release
	}

	return h.deployed
}

func (h *helmInstalls) Deployed(context.Context, string) (*helm.Release, error) {
	return h.lastDeployed(), nil
}

func (h *helmInstalls) Status(context.Context, string, ...util.Mod[action.Status]) (*helm.Release, error) {
	release := h.release

	if h.onStatus != nil {
		h.onStatus()
	}

	return release, nil
}

func (h *helmInstalls) Install(_ context.Context, _ helm.Chart, values helm.Values, mods ...util.Mod[action.Install]) (*helm.Release, error) {
	var in action.Install
	util.ApplyMods(&in, mods...)

	if in.DryRun {
		h.dryRuns++

		if h.dryRunErr != nil {
			return nil, h.dryRunErr
		}
	} else {
		h.installs++
	}

	if !goStrings.Contains(string(values), "database") {
		return nil, errors.Errorf("database name is required")
	}

	release := &helm.Release{Name: in.ReleaseName, Version: 1, Labels: in.Labels, Values: values, Info: helm.ReleaseInfo{Status: helmRelease.StatusDeployed}}

	if in.DryRun {
		return release, nil
	}

	if h.err != nil {
		// As Helm does, a failed install is stored as a failed release
		release.Info.Status = helmRelease.StatusFailed
		h.release = release

		if h.concurrent != nil {
			h.release = h.concurrent
		}

		return nil, h.err
	}

	h.release = release

	return release, nil
}

func (h *helmInstalls) Uninstall(context.Context, string, ...util.Mod[action.Uninstall]) (*helm.UninstallRelease, error) {
	h.uninstalls++

	if h.cleanupErr != nil {
		return nil, h.cleanupErr
	}

	h.release, h.deployed = nil, nil

	return nil, nil
}

func (h *helmInstalls) Rollback(_ context.Context, _ string, mods ...util.Mod[action.Rollback]) error {
	var in action.Rollback
	util.ApplyMods(&in, mods...)

	h.rollbacks++

	if h.cleanupErr != nil {
		return h.cleanupErr
	}

	// As Helm does, without the version the release is rolled back to the revision before the current one, which is
	// not known here
	target := h.lastDeployed()
	if target == nil || in.Version != target.Version {
		return errors.Errorf("release has no %d version", in.Version)
	}

	h.rollbackVersions = append(h.rollbackVersions, in.Version)

	// As Helm does, the revision is deployed again as the next one
	after := *target
	after.Version = h.release.Version + 1
	h.release = &after

	return nil
}

func (h *helmInstalls) Upgrade(_ context.Context, _ string, _ helm.Chart, values helm.Values, mods ...util.Mod[action.Upgrade]) (*helm.UpgradeResponse, error) {
	var in action.Upgrade
	util.ApplyMods(&in, mods...)

	h.upgrades++

	before := h.release
	h.deployed = h.lastDeployed()

	// As Helm does, a failed upgrade is stored as a failed version of the release
	after := *before
	after.Version++
	after.Values = values
	after.Labels = in.Labels
	after.Info.Status = helmRelease.StatusDeployed
	if h.err != nil {
		after.Info.Status = helmRelease.StatusFailed
	}
	h.release = &after

	if h.err != nil {
		return nil, h.err
	}

	return &helm.UpgradeResponse{Before: before, After: h.release}, nil
}

// workflowEnv handles the workflow app of the chart in a fake cluster
type workflowEnv struct {
	h *handler

	// reconcile handles the workflow until it settles
	reconcile func(t *testing.T) *platformApi.ArangoPlatformWorkflow

	// elapse moves the last attempt to the past
	elapse func(t *testing.T, condition sharedApi.ConditionType)

	// update changes the values of the workflow
	update func(t *testing.T, values string)
}

func newWorkflowEnv(t *testing.T, c *helmInstalls) workflowEnv {
	var e workflowEnv

	const ns = "test"

	client := kclient.NewFakeClient()
	workflows := client.Arango().PlatformV1().ArangoPlatformWorkflows(ns)

	// As the API server does, refuse an update of an outdated object, which the fake client accepts
	fakeClient, ok := client.Arango().(*fakeClientSet.Clientset)
	require.True(t, ok)
	fakeClient.PrependReactor("update", "arangoplatformworkflows", func(a clientgoTesting.Action) (bool, runtime.Object, error) {
		wf := a.(clientgoTesting.UpdateAction).GetObject().(*platformApi.ArangoPlatformWorkflow)

		obj, err := fakeClient.Tracker().Get(a.GetResource(), a.GetNamespace(), wf.GetName())
		if err != nil {
			return true, nil, err
		}

		current := obj.(*platformApi.ArangoPlatformWorkflow).GetResourceVersion()
		if wf.GetResourceVersion() != current {
			return true, nil, apiErrors.NewConflict(a.GetResource().GroupResource(), wf.GetName(), errors.Errorf("outdated"))
		}

		version, _ := strconv.Atoi(current)
		wf.SetResourceVersion(strconv.Itoa(version + 1))

		return false, nil, nil
	})

	e.h = &handler{
		client:        client.Arango(),
		kubeClient:    client.Kubernetes(),
		eventRecorder: event.NewEventRecorder("mock", client.Kubernetes()).NewInstance(Group(), Version(), Kind()),
		helm:          c,
		Cache:         platform.NewCache(0),
	}

	_, err := client.Arango().DatabaseV1().ArangoDeployments(ns).Create(t.Context(), &api.ArangoDeployment{
		ObjectMeta: meta.ObjectMeta{Name: "deployment", Namespace: ns},
	}, meta.CreateOptions{})
	require.NoError(t, err)

	spec := platformApi.ArangoPlatformChartSpec{Definition: sharedApi.Data("chart")}

	chart := &platformApi.ArangoPlatformChart{
		ObjectMeta: meta.ObjectMeta{Name: "chart", Namespace: ns},
		Spec:       spec,
		Status: platformApi.ArangoPlatformChartStatus{
			Info: &platformApi.ChartStatusInfo{
				Definition: spec.Definition,
				Checksum:   spec.Checksum(),
				Valid:      true,
				Details:    &platformApi.ChartDetails{Name: "chart", Version: "1.0.0"},
			},
		},
	}
	chart.Status.Conditions.Update(platformApi.ReadyCondition, true, "Ready", "Ready")

	_, err = client.Arango().PlatformV1().ArangoPlatformCharts(ns).Create(t.Context(), chart, meta.CreateOptions{})
	require.NoError(t, err)

	_, err = workflows.Create(t.Context(), &platformApi.ArangoPlatformWorkflow{
		ObjectMeta: meta.ObjectMeta{Name: "app", Namespace: ns, Generation: 1},
		Spec: platformApi.ArangoPlatformWorkflowSpec{
			Deployment: &sharedApi.Object{Name: "deployment"},
			Chart:      &sharedApi.Object{Name: "chart"},
		},
	}, meta.CreateOptions{})
	require.NoError(t, err)

	e.reconcile = func(t *testing.T) *platformApi.ArangoPlatformWorkflow {
		for i := 0; i < 64; i++ {
			err := e.h.Handle(t.Context(), operation.Item{
				ItemGVK:   operation.ItemGVK{Group: Group(), Version: Version(), Kind: Kind()},
				Operation: operation.Update,
				ItemName:  operation.ItemName{Namespace: ns, Name: "app"},
			})
			if err != nil {
				// An invalid configuration is not an error, which would be repeated with the back-off
				require.True(t, operator.IsReconcile(err), "unexpected error: %v", err)
			}
		}

		wf, err := workflows.Get(t.Context(), "app", meta.GetOptions{})
		require.NoError(t, err)
		return wf
	}

	e.elapse = func(t *testing.T, condition sharedApi.ConditionType) {
		wf, err := workflows.Get(t.Context(), "app", meta.GetOptions{})
		require.NoError(t, err)

		id := wf.Status.Conditions.Index(condition)
		wf.Status.Conditions[id].LastUpdateTime = meta.NewTime(time.Now().Add(-retryInterval))

		_, err = workflows.UpdateStatus(t.Context(), wf, meta.UpdateOptions{})
		require.NoError(t, err)
	}

	e.update = func(t *testing.T, values string) {
		wf, err := workflows.Get(t.Context(), "app", meta.GetOptions{})
		require.NoError(t, err)

		wf.Generation++
		wf.Spec.Values = sharedApi.Any(values)

		_, err = workflows.Update(t.Context(), wf, meta.UpdateOptions{})
		require.NoError(t, err)
	}

	return e
}

func Test_Handle_Retry(t *testing.T) {
	c := &helmInstalls{}
	e := newWorkflowEnv(t, c)
	reconcile, elapse, update := e.reconcile, e.elapse, e.update

	// requested returns the values the release of the workflow should have
	requested := func(t *testing.T, wf *platformApi.ArangoPlatformWorkflow) sharedApi.Any {
		values, err := requestedValues(wf, &wf.Status, &api.ArangoDeployment{ObjectMeta: meta.ObjectMeta{Name: "deployment"}})
		require.NoError(t, err)
		return values
	}

	// deployed asserts that the status has the values of the release, with the given database
	deployed := func(t *testing.T, wf *platformApi.ArangoPlatformWorkflow, database string) {
		require.JSONEq(t, string(c.release.Values), string(wf.Status.Values))

		values, err := helm.Values(wf.Status.Values).Marshal()
		require.NoError(t, err)
		require.Equal(t, database, values["database"])
		require.Contains(t, values, platformValuesKey)
	}

	// installed asserts the Installed condition
	installed := func(t *testing.T, wf *platformApi.ArangoPlatformWorkflow, status bool, message string) {
		c, ok := wf.Status.Conditions.Get(platformApi.InstalledCondition)
		require.True(t, ok)
		require.Equal(t, status, c.IsTrue())
		require.Equal(t, message, c.Message)
		require.Equal(t, util.SHA256FromStringArray(wf.Status.ChartInfo.Checksum, requested(t, wf).SHA256()), c.Hash)
		require.NotNil(t, c.Revision)
		require.Equal(t, wf.GetGeneration(), *c.Revision)
		require.Equal(t, status, wf.Status.Conditions.IsTrue(platformApi.ReadyCondition))
	}

	t.Run("Invalid", func(t *testing.T) {
		wf := reconcile(t)

		require.False(t, wf.Status.Conditions.IsTrue(platformApi.ReadyCondition))
		_, ok := wf.Status.Conditions.Get(platformApi.InstalledCondition)
		require.False(t, ok)
		require.Equal(t, 1, c.dryRuns)
		require.Zero(t, c.installs)

		// There is no release yet, so the requested values are set
		require.Equal(t, requested(t, wf), wf.Status.Values)
	})

	t.Run("Invalid, after the interval", func(t *testing.T) {
		elapse(t, platformApi.ConfigurationValidCondition)

		reconcile(t)

		require.Equal(t, 2, c.dryRuns)
		require.Zero(t, c.installs)
	})

	t.Run("Install fails", func(t *testing.T) {
		c.err = errors.Errorf("install is forbidden")
		update(t, `{"database":"a"}`)

		installed(t, reconcile(t), false, "install is forbidden")
		require.Equal(t, 3, c.dryRuns)
		require.Equal(t, 1, c.installs)

		// The failed release is not left
		require.Equal(t, 1, c.uninstalls)
		require.Nil(t, c.release)
	})

	t.Run("Install fails again after the interval", func(t *testing.T) {
		elapse(t, platformApi.InstalledCondition)

		installed(t, reconcile(t), false, "install is forbidden")
		require.Equal(t, 3, c.dryRuns)
		require.Equal(t, 2, c.installs)
	})

	t.Run("Installed after the interval", func(t *testing.T) {
		c.err = nil
		reconcile(t)
		require.Equal(t, 2, c.installs)

		elapse(t, platformApi.InstalledCondition)

		wf := reconcile(t)
		installed(t, wf, true, "Release is installed")
		require.Equal(t, 3, c.installs)
		require.Zero(t, c.upgrades)
		deployed(t, wf, "a")
	})

	t.Run("Refused values keep the ones of the release in the status", func(t *testing.T) {
		update(t, `{"other":"a"}`)

		wf := reconcile(t)
		require.False(t, wf.Status.Conditions.IsTrue(platformApi.ConfigurationValidCondition))
		require.EqualValues(t, 1, wf.Status.Release.Version)
		require.Zero(t, c.upgrades)
		deployed(t, wf, "a")
	})

	t.Run("Upgrade fails", func(t *testing.T) {
		c.err = errors.Errorf("upgrade is forbidden")
		update(t, `{"database":"b"}`)

		wf := reconcile(t)
		installed(t, wf, false, "upgrade is forbidden")
		require.Equal(t, 1, c.upgrades)
		deployed(t, wf, "a")

		// The release is rolled back after a failed upgrade, not uninstalled
		require.Equal(t, 1, c.rollbacks)
		require.Equal(t, 2, c.uninstalls)
		require.NotNil(t, c.release)
		require.Equal(t, helmRelease.StatusDeployed, c.release.Info.Status)
	})

	t.Run("Upgrade fails again after the interval", func(t *testing.T) {
		elapse(t, platformApi.InstalledCondition)

		installed(t, reconcile(t), false, "upgrade is forbidden")
		require.Equal(t, 2, c.upgrades)
		require.Equal(t, 2, c.rollbacks)
	})

	t.Run("Upgrade and rollback fail", func(t *testing.T) {
		c.cleanupErr = errors.Errorf("rollback is forbidden")
		elapse(t, platformApi.InstalledCondition)

		installed(t, reconcile(t), false, "upgrade is forbidden")
		require.Equal(t, 3, c.upgrades)
		require.Equal(t, 3, c.rollbacks)
		require.Equal(t, helmRelease.StatusFailed, c.release.Info.Status)

		// The next failed upgrade is rolled back to the last deployed revision, which is not the one before it
		c.cleanupErr = nil
		elapse(t, platformApi.InstalledCondition)

		wf := reconcile(t)
		installed(t, wf, false, "upgrade is forbidden")
		require.Equal(t, 4, c.upgrades)
		require.Equal(t, 4, c.rollbacks)
		require.Equal(t, helmRelease.StatusDeployed, c.release.Info.Status)
		deployed(t, wf, "a")
	})

	t.Run("Changed values are upgraded without the interval", func(t *testing.T) {
		c.err = nil
		update(t, `{"database":"c"}`)

		wf := reconcile(t)
		installed(t, wf, true, "Release is installed")
		deployed(t, wf, "c")
		require.Equal(t, 5, c.upgrades)
		require.Equal(t, 3, c.installs)
	})

	t.Run("Upgraded once the dry run passes, without a change of the workflow", func(t *testing.T) {
		c.dryRunErr = errors.Errorf("a resource is missing")
		update(t, `{"database":"d"}`)

		wf := reconcile(t)
		require.False(t, wf.Status.Conditions.IsTrue(platformApi.ConfigurationValidCondition))
		require.False(t, wf.Status.Conditions.IsTrue(platformApi.ReadyCondition))
		require.Equal(t, 5, c.upgrades)

		c.dryRunErr = nil
		elapse(t, platformApi.ConfigurationValidCondition)

		installed(t, reconcile(t), true, "Release is installed")
		require.Equal(t, 6, c.upgrades)
	})

	t.Run("Installed once the dry run passes, without a change of the workflow", func(t *testing.T) {
		c.release = nil
		c.dryRunErr = errors.Errorf("a resource is missing")
		update(t, `{"database":"e"}`)

		reconcile(t)
		require.Equal(t, 3, c.installs)

		c.dryRunErr = nil
		elapse(t, platformApi.ConfigurationValidCondition)

		installed(t, reconcile(t), true, "Release is installed")
		require.Equal(t, 4, c.installs)
		require.Equal(t, 6, c.upgrades)
	})

	t.Run("Ready again once the values of the release are restored", func(t *testing.T) {
		update(t, `{"other":"a"}`)
		require.False(t, reconcile(t).Status.Conditions.IsTrue(platformApi.ReadyCondition))

		update(t, `{"database":"e"}`)
		installed(t, reconcile(t), true, "Release is installed")
		require.Equal(t, 4, c.installs)
		require.Equal(t, 6, c.upgrades)
	})
}

// Test_Handle_Uninstall checks which releases are uninstalled together with the workflow
func Test_Handle_Uninstall(t *testing.T) {
	// existing is a release installed before the workflow was created
	existing := func() *helm.Release {
		return &helm.Release{
			Name:    "app",
			Version: 1,
			Labels:  map[string]string{utilConstants.HelmLabelArangoDBManaged: "true"},
			Values:  helm.Values(`{"database":"existing"}`),
			Info:    helm.ReleaseInfo{Status: helmRelease.StatusDeployed},
		}
	}

	// installed is a release the workflow installed, which is not in its status
	installed := func(status helmRelease.Status) *helm.Release {
		return &helm.Release{
			Name:    "app",
			Version: 1,
			Labels:  platformLabels.GetLabels("deployment", "chart", platformLabels.WithDeploymentName("deployment"), platformLabels.WithType(utilConstants.HelmTypeService), platformLabels.WithManagedBy(utilConstants.HelmManagedByWorkflows)),
			Values:  helm.Values(`{"database":"installed"}`),
			Info:    helm.ReleaseInfo{Status: status},
		}
	}

	// remove runs the finalizer of the workflow, and tells if the release was uninstalled
	remove := func(t *testing.T, e workflowEnv, c *helmInstalls, wf *platformApi.ArangoPlatformWorkflow) bool {
		uninstalls := c.uninstalls

		wf = wf.DeepCopy()
		wf.Finalizers = []string{platformApi.FinalizerArangoPlatformWorkflowRelease}

		finalizer, err := e.h.finalizer(t.Context(), wf)
		require.NoError(t, err)
		require.Equal(t, platformApi.FinalizerArangoPlatformWorkflowRelease, finalizer)

		return c.uninstalls > uninstalls
	}

	// discovered marks the workflow as created by the discovery
	discovered := func(t *testing.T, e workflowEnv) {
		workflows := e.h.client.PlatformV1().ArangoPlatformWorkflows("test")

		wf, err := workflows.Get(t.Context(), "app", meta.GetOptions{})
		require.NoError(t, err)

		wf.Annotations = map[string]string{utilConstants.AnnotationArangoDBDiscovered: "true"}

		_, err = workflows.Update(t.Context(), wf, meta.UpdateOptions{})
		require.NoError(t, err)
	}

	t.Run("Installed", func(t *testing.T) {
		c := &helmInstalls{}
		e := newWorkflowEnv(t, c)
		e.update(t, `{"database":"a"}`)

		wf := e.reconcile(t)
		require.Equal(t, utilConstants.HelmManagedByWorkflows, c.release.Labels[utilConstants.HelmLabelArangoDBManagedBy])
		require.True(t, remove(t, e, c, wf))
	})

	t.Run("Install fails", func(t *testing.T) {
		c := &helmInstalls{err: errors.Errorf("install is forbidden")}
		e := newWorkflowEnv(t, c)
		e.update(t, `{"database":"a"}`)

		wf := e.reconcile(t)
		require.Equal(t, 1, c.installs)
		require.Equal(t, 1, c.uninstalls)
		require.Nil(t, c.release)
		require.False(t, remove(t, e, c, wf))
	})

	t.Run("Install and its cleanup fail", func(t *testing.T) {
		c := &helmInstalls{err: errors.Errorf("install is forbidden"), cleanupErr: errors.Errorf("uninstall is forbidden")}
		e := newWorkflowEnv(t, c)
		e.update(t, `{"database":"a"}`)

		// The release which is left belongs to the workflow
		wf := e.reconcile(t)
		require.Equal(t, 1, c.uninstalls)
		require.NotNil(t, wf.Status.Release)
		require.Empty(t, wf.Status.Release.Hash)

		c.err, c.cleanupErr = nil, nil
		require.True(t, remove(t, e, c, wf))
	})

	t.Run("Installed after the cleanup of a failed install failed", func(t *testing.T) {
		c := &helmInstalls{err: errors.Errorf("install is forbidden"), cleanupErr: errors.Errorf("uninstall is forbidden")}
		e := newWorkflowEnv(t, c)
		e.update(t, `{"database":"a"}`)
		e.reconcile(t)

		// The release which is left is upgraded
		c.err, c.cleanupErr = nil, nil
		e.elapse(t, platformApi.InstalledCondition)

		wf := e.reconcile(t)
		require.Equal(t, 1, c.upgrades)
		require.True(t, wf.Status.Conditions.IsTrue(platformApi.ReadyCondition))
	})

	t.Run("Install fails, as another release was installed at the same time", func(t *testing.T) {
		c := &helmInstalls{err: errors.Errorf("cannot re-use a name that is still in use"), concurrent: existing()}
		e := newWorkflowEnv(t, c)
		e.update(t, `{"database":"a"}`)

		wf := e.reconcile(t)
		require.Equal(t, 1, c.installs)
		require.Zero(t, c.uninstalls)
		require.Nil(t, wf.Status.Release)
		require.False(t, remove(t, e, c, wf))
		require.Equal(t, existing(), c.release)
	})

	for name, values := range map[string]string{
		"invalid": `{}`,
		"valid":   `{"database":"a"}`,
	} {
		t.Run("Existing release, the configuration is "+name, func(t *testing.T) {
			c := &helmInstalls{release: existing()}
			e := newWorkflowEnv(t, c)
			e.update(t, values)

			wf := e.reconcile(t)

			condition, ok := wf.Status.Conditions.Get(platformApi.ConfigurationValidCondition)
			require.True(t, ok)
			require.False(t, condition.IsTrue())
			require.Contains(t, condition.Message, "cannot re-use a name that is still in use")

			// The release is not touched
			require.Nil(t, wf.Status.Release)
			require.Zero(t, c.installs+c.upgrades)
			require.False(t, remove(t, e, c, wf))
			require.Equal(t, existing(), c.release)
		})
	}

	t.Run("Existing release, installed after the check of the configuration", func(t *testing.T) {
		c := &helmInstalls{err: errors.Errorf("install is forbidden")}
		e := newWorkflowEnv(t, c)
		e.update(t, `{"database":"a"}`)

		wf := e.reconcile(t)
		require.True(t, wf.Status.Conditions.IsTrue(platformApi.ConfigurationValidCondition))
		require.Equal(t, 1, c.installs)

		c.err = nil
		c.release = existing()
		e.elapse(t, platformApi.InstalledCondition)

		wf = e.reconcile(t)

		condition, ok := wf.Status.Conditions.Get(platformApi.InstalledCondition)
		require.True(t, ok)
		require.False(t, condition.IsTrue())
		require.Contains(t, condition.Message, "cannot re-use a name that is still in use")

		require.Zero(t, c.upgrades)
		require.False(t, remove(t, e, c, wf))
	})

	t.Run("Existing release, the discovery runs before the configuration is refused", func(t *testing.T) {
		c := &helmInstalls{release: existing()}
		e := newWorkflowEnv(t, c)
		e.update(t, `{}`)

		// The workflow has no creation time, so it is older than discoveryWorkflowAge
		require.NoError(t, e.h.ensureDiscoveredWorkflow(t.Context(), &api.ArangoDeployment{
			ObjectMeta: meta.ObjectMeta{Name: "deployment", Namespace: "test"},
		}, c.release))

		wf := e.reconcile(t)
		require.False(t, wf.Status.Conditions.IsTrue(platformApi.ConfigurationValidCondition))
		require.Nil(t, wf.Status.Release)

		// SchedulerV2 removes the workflow of the failed call, the release stays
		require.False(t, remove(t, e, c, wf))
		require.Equal(t, existing(), c.release)
	})

	t.Run("Existing release, set by the discovery", func(t *testing.T) {
		c := &helmInstalls{release: existing(), err: errors.Errorf("upgrade is forbidden")}
		e := newWorkflowEnv(t, c)
		discovered(t, e)
		e.update(t, `{"database":"a"}`)

		require.Nil(t, e.reconcile(t).Status.Release)

		require.NoError(t, e.h.ensureDiscoveredWorkflow(t.Context(), &api.ArangoDeployment{
			ObjectMeta: meta.ObjectMeta{Name: "deployment", Namespace: "test"},
		}, c.release))
		e.elapse(t, platformApi.ConfigurationValidCondition)

		// The release is rolled back if the upgrade fails, and still belongs to the workflow
		wf := e.reconcile(t)
		require.Equal(t, 1, c.upgrades)
		require.NotNil(t, wf.Status.Release)
		require.Empty(t, wf.Status.Release.Hash)
		require.JSONEq(t, `{"database":"existing"}`, string(wf.Status.Values))

		c.err = nil
		e.elapse(t, platformApi.InstalledCondition)

		wf = e.reconcile(t)
		require.Equal(t, 2, c.upgrades)
		require.True(t, wf.Status.Conditions.IsTrue(platformApi.ReadyCondition))
		require.NotEmpty(t, wf.Status.Release.Hash)
		require.Equal(t, utilConstants.HelmManagedByWorkflows, c.release.Labels[utilConstants.HelmLabelArangoDBManagedBy])
		require.True(t, remove(t, e, c, wf))
	})

	t.Run("Existing release, set by the discovery while the workflow is handled", func(t *testing.T) {
		c := &helmInstalls{release: existing()}
		e := newWorkflowEnv(t, c)
		discovered(t, e)
		e.update(t, `{"database":"a"}`)

		// The handler has read the workflow already
		c.onStatus = func() {
			c.onStatus = nil

			require.NoError(t, e.h.ensureDiscoveredWorkflow(t.Context(), &api.ArangoDeployment{
				ObjectMeta: meta.ObjectMeta{Name: "deployment", Namespace: "test"},
			}, c.release))
		}

		// It does not remove the release from the status, so the next discovery is not needed
		wf := e.reconcile(t)
		require.NotNil(t, wf.Status.Release)
		require.Equal(t, 1, c.upgrades)
		require.True(t, wf.Status.Conditions.IsTrue(platformApi.ReadyCondition))
	})

	t.Run("Interrupted install, set by the discovery", func(t *testing.T) {
		release := installed(helmRelease.StatusPendingInstall)

		c := &helmInstalls{release: release}
		e := newWorkflowEnv(t, c)
		e.update(t, `{"database":"a"}`)

		require.NoError(t, e.h.ensureDiscoveredWorkflow(t.Context(), &api.ArangoDeployment{
			ObjectMeta: meta.ObjectMeta{Name: "deployment", Namespace: "test"},
		}, release))

		wf := e.reconcile(t)
		require.Equal(t, 1, c.uninstalls)
		require.Equal(t, 1, c.installs)
		require.True(t, wf.Status.Conditions.IsTrue(platformApi.ReadyCondition))
	})

	t.Run("Discovered without a chart", func(t *testing.T) {
		release := existing()
		release.Labels[utilConstants.LabelArangoDBDeploymentName] = "deployment"

		c := &helmInstalls{release: release}
		e := newWorkflowEnv(t, c)

		workflows := e.h.client.PlatformV1().ArangoPlatformWorkflows("test")
		wf, err := workflows.Get(t.Context(), "app", meta.GetOptions{})
		require.NoError(t, err)
		wf.Spec.Chart = nil
		_, err = workflows.Update(t.Context(), wf, meta.UpdateOptions{})
		require.NoError(t, err)

		wf = e.reconcile(t)
		require.JSONEq(t, `{"database":"existing"}`, string(wf.Status.Values))

		// The release was replaced by one of another deployment, which is not uninstalled, also if the status still has
		// the release of the workflow
		release.Labels[utilConstants.LabelArangoDBDeploymentName] = "other"
		require.False(t, remove(t, e, c, wf))

		other := e.reconcile(t)
		require.Empty(t, other.Status.Values)
		require.False(t, remove(t, e, c, other))

		release.Labels[utilConstants.LabelArangoDBDeploymentName] = "deployment"
		require.True(t, remove(t, e, c, wf))
	})

	t.Run("Interrupted install", func(t *testing.T) {
		c := &helmInstalls{release: installed(helmRelease.StatusPendingInstall)}
		e := newWorkflowEnv(t, c)
		e.update(t, `{"database":"a"}`)

		// The release of the workflow is taken over without the discovery, and installed again
		wf := e.reconcile(t)
		require.Equal(t, 1, c.uninstalls)
		require.Equal(t, 1, c.installs)
		require.True(t, wf.Status.Conditions.IsTrue(platformApi.ReadyCondition))
		require.True(t, remove(t, e, c, wf))
	})

	t.Run("Installed, but the status was not saved", func(t *testing.T) {
		c := &helmInstalls{release: installed(helmRelease.StatusDeployed)}
		e := newWorkflowEnv(t, c)
		e.update(t, `{"database":"a"}`)

		// The hash of the release is not known, so it is upgraded
		wf := e.reconcile(t)
		require.Zero(t, c.installs+c.uninstalls)
		require.Equal(t, 1, c.upgrades)
		require.True(t, wf.Status.Conditions.IsTrue(platformApi.ReadyCondition))
		require.NotEmpty(t, wf.Status.Release.Hash)
		require.True(t, remove(t, e, c, wf))
	})

	t.Run("Installed after the check of the configuration, by the workflow", func(t *testing.T) {
		c := &helmInstalls{err: errors.Errorf("install is forbidden")}
		e := newWorkflowEnv(t, c)
		e.update(t, `{"database":"a"}`)

		wf := e.reconcile(t)
		require.True(t, wf.Status.Conditions.IsTrue(platformApi.ConfigurationValidCondition))
		require.Nil(t, wf.Status.Release)

		c.err = nil
		c.release = installed(helmRelease.StatusDeployed)
		e.elapse(t, platformApi.InstalledCondition)

		wf = e.reconcile(t)
		require.Equal(t, 1, c.upgrades)
		require.True(t, wf.Status.Conditions.IsTrue(platformApi.ReadyCondition))
	})

	for name, label := range map[string]string{
		"Release of a workflow with another chart":      utilConstants.HelmLabelArangoDBChart,
		"Release of a workflow of another deployment":   utilConstants.LabelArangoDBDeploymentName,
		"Release which was not installed by a workflow": utilConstants.HelmLabelArangoDBManagedBy,
		"Release which is not managed by the platform":  utilConstants.HelmLabelArangoDBManaged,
	} {
		t.Run(name, func(t *testing.T) {
			release := installed(helmRelease.StatusDeployed)
			release.Labels[label] = "other"

			c := &helmInstalls{release: release}
			e := newWorkflowEnv(t, c)
			e.update(t, `{"database":"a"}`)

			wf := e.reconcile(t)

			condition, ok := wf.Status.Conditions.Get(platformApi.ConfigurationValidCondition)
			require.True(t, ok)
			require.False(t, condition.IsTrue())
			require.Contains(t, condition.Message, "cannot re-use a name that is still in use")

			require.Nil(t, wf.Status.Release)
			require.Zero(t, c.installs+c.upgrades+c.uninstalls)
			require.False(t, remove(t, e, c, wf))
		})
	}
}

// Test_Handle_Recovery checks how a release, whose last action was interrupted, is recovered
func Test_Handle_Recovery(t *testing.T) {
	// install installs the release of the workflow
	install := func(t *testing.T) (workflowEnv, *helmInstalls) {
		c := &helmInstalls{}
		e := newWorkflowEnv(t, c)
		e.update(t, `{"database":"a"}`)

		require.True(t, e.reconcile(t).Status.Conditions.IsTrue(platformApi.ReadyCondition))
		require.Equal(t, 1, c.installs)

		return e, c
	}

	for _, status := range []helmRelease.Status{helmRelease.StatusUninstalling, helmRelease.StatusUninstalled} {
		t.Run("Release is "+status.String(), func(t *testing.T) {
			e, c := install(t)

			// Helm refuses to upgrade such a release, so it is uninstalled again, and installed
			c.release.Info.Status = status

			wf := e.reconcile(t)
			require.Equal(t, 1, c.uninstalls)
			require.Equal(t, 2, c.installs)
			require.Zero(t, c.upgrades)
			require.True(t, wf.Status.Conditions.IsTrue(platformApi.ReadyCondition))
		})
	}

	for _, status := range []helmRelease.Status{helmRelease.StatusPendingUpgrade, helmRelease.StatusPendingRollback} {
		t.Run("Release is "+status.String(), func(t *testing.T) {
			e, c := install(t)

			// The upgrade to the second revision failed, and the third one is pending. The revision before it is not
			// the deployed one.
			pending := *c.release
			pending.Version = 3
			pending.Info.Status = status

			c.deployed, c.release = c.release, &pending

			wf := e.reconcile(t)
			require.Equal(t, []int{1}, c.rollbackVersions)
			require.Equal(t, helmRelease.StatusDeployed, c.release.Info.Status)
			require.True(t, wf.Status.Conditions.IsTrue(platformApi.ReadyCondition))
		})
	}
}

// Test_Handle_FailedUpgradeWithAppliedHash checks a release which is failed while the status has the hash of the requested
// chart and values, as the status of an older operator has it after a failed upgrade, and the one of a failed release which
// was taken over. The upgrade which fails again is rolled back to the deployed revision, which must not be reported as the
// requested one.
func Test_Handle_FailedUpgradeWithAppliedHash(t *testing.T) {
	c := &helmInstalls{}
	e := newWorkflowEnv(t, c)
	e.update(t, `{"database":"a"}`)

	require.True(t, e.reconcile(t).Status.Conditions.IsTrue(platformApi.InstalledCondition))

	// The upgrade to the new values failed
	e.update(t, `{"database":"b"}`)

	objects := e.h.client.PlatformV1().ArangoPlatformWorkflows("test")

	obj, err := objects.Get(t.Context(), "app", meta.GetOptions{})
	require.NoError(t, err)

	values, err := requestedValues(obj, &obj.Status, &api.ArangoDeployment{ObjectMeta: meta.ObjectMeta{Name: "deployment"}})
	require.NoError(t, err)

	failed := *c.release
	failed.Version = 2
	failed.Values = helm.Values(values)
	failed.Info.Status = helmRelease.StatusFailed

	c.deployed, c.release = c.release, &failed

	obj.Status.Release.Version = 2
	obj.Status.Release.Hash = util.SHA256FromStringArray(obj.Status.ChartInfo.Checksum, values.SHA256())
	obj.Status.Release.Info.Status = helmRelease.StatusFailed

	_, err = objects.UpdateStatus(t.Context(), obj, meta.UpdateOptions{})
	require.NoError(t, err)

	c.err = errors.Errorf("upgrade is forbidden")

	obj = e.reconcile(t)
	require.Equal(t, 1, c.upgrades)
	require.Equal(t, 1, c.rollbacks)
	require.False(t, obj.Status.Conditions.IsTrue(platformApi.InstalledCondition))

	// The deployed revision has the old values, so the release is not installed, and the upgrade is repeated
	e.elapse(t, platformApi.InstalledCondition)

	obj = e.reconcile(t)
	require.Equal(t, helmRelease.StatusDeployed, c.release.Info.Status)
	require.Contains(t, string(c.release.Values), `"database":"a"`)
	require.False(t, obj.Status.Conditions.IsTrue(platformApi.InstalledCondition))
	require.False(t, obj.Status.Conditions.IsTrue(platformApi.ReadyCondition))
	require.Equal(t, 2, c.upgrades)

	c.err = nil
	e.elapse(t, platformApi.InstalledCondition)

	obj = e.reconcile(t)
	require.True(t, obj.Status.Conditions.IsTrue(platformApi.InstalledCondition))
	require.True(t, obj.Status.Conditions.IsTrue(platformApi.ReadyCondition))
	require.Contains(t, string(c.release.Values), `"database":"b"`)
}
