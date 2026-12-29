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
	goStrings "strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"helm.sh/helm/v3/pkg/action"
	helmRelease "helm.sh/helm/v3/pkg/release"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	platformApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1"
	sharedApi "github.com/arangodb/kube-arangodb/pkg/apis/shared/v1"
	platform "github.com/arangodb/kube-arangodb/pkg/handlers/platform"
	operator "github.com/arangodb/kube-arangodb/pkg/operatorV2"
	"github.com/arangodb/kube-arangodb/pkg/operatorV2/event"
	"github.com/arangodb/kube-arangodb/pkg/operatorV2/operation"
	"github.com/arangodb/kube-arangodb/pkg/util"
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
	}

	status := &platformApi.ArangoPlatformWorkflowStatus{
		ChartInfo: &platformApi.ChartStatusInfo{Definition: sharedApi.Data("chart"), Checksum: "chart-1"},
		Values:    sharedApi.Any(`{"a":"b"}`),
	}

	// elapse moves the last check of the configuration to the past
	elapse := func(d time.Duration) {
		id := status.Conditions.Index(platformApi.ConfigurationValidCondition)
		status.Conditions[id].LastUpdateTime = meta.NewTime(time.Now().Add(-d))
	}

	run := func(t *testing.T, executed, changed bool) sharedApi.Condition {
		runs := c.runs

		got, err := h.HandleConfiguration(t.Context(), operation.Item{}, extension, status, nil, nil)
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
		require.JSONEq(t, string(status.Values), string(c.values))

		condition, ok := status.Conditions.Get(platformApi.ConfigurationValidCondition)
		require.True(t, ok)
		require.Equal(t, util.SHA256FromStringArray(status.ChartInfo.Checksum, status.Values.SHA256()), condition.Hash)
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
		status.Values = sharedApi.Any(`{"a":"c"}`)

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
		status.Values = sharedApi.Any(`{"a":"d"}`)

		require.True(t, run(t, true, true).IsTrue())
	})

	t.Run("Invalid, chart changed", func(t *testing.T) {
		c.err = errors.Errorf("a is required")
		status.ChartInfo.Checksum = "chart-2"

		require.False(t, run(t, true, true).IsTrue())
	})

	t.Run("Existing release is rendered as an upgrade", func(t *testing.T) {
		c.err = nil
		c.release = &helm.Release{Name: "app"}
		elapse(retryInterval)

		require.True(t, run(t, true, true).IsTrue())
		require.True(t, c.install.IsUpgrade)
	})
}

// helmInstalls is a Helm client which fails without the database value, and counts the dry runs, installs and upgrades
type helmInstalls struct {
	helm.Client

	dryRuns, installs, upgrades, uninstalls int

	// err is returned by the install and the upgrade, but not by the dry run
	err error

	// dryRunErr is returned by the dry run
	dryRunErr error

	release *helm.Release
}

func (h *helmInstalls) Status(context.Context, string, ...util.Mod[action.Status]) (*helm.Release, error) {
	return h.release, nil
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

	release := &helm.Release{Name: in.ReleaseName, Version: 1, Labels: in.Labels, Info: helm.ReleaseInfo{Status: helmRelease.StatusDeployed}}

	if in.DryRun {
		return release, nil
	}

	h.release = release

	if h.err != nil {
		// As Helm does, a failed install is stored as a failed release
		release.Info.Status = helmRelease.StatusFailed

		return nil, h.err
	}

	return release, nil
}

func (h *helmInstalls) Uninstall(context.Context, string, ...util.Mod[action.Uninstall]) (*helm.UninstallRelease, error) {
	h.uninstalls++
	h.release = nil

	return nil, nil
}

func (h *helmInstalls) Upgrade(_ context.Context, _ string, _ helm.Chart, _ helm.Values, _ ...util.Mod[action.Upgrade]) (*helm.UpgradeResponse, error) {
	h.upgrades++

	before := h.release

	// As Helm does, a failed upgrade is stored as a failed version of the release
	after := *before
	after.Version++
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

func Test_Handle_Retry(t *testing.T) {
	const ns = "test"

	client := kclient.NewFakeClient()
	workflows := client.Arango().PlatformV1().ArangoPlatformWorkflows(ns)

	c := &helmInstalls{}
	h := &handler{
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

	reconcile := func(t *testing.T) *platformApi.ArangoPlatformWorkflow {
		for i := 0; i < 64; i++ {
			err := h.Handle(t.Context(), operation.Item{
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

	// elapse moves the last attempt to the past
	elapse := func(t *testing.T, condition sharedApi.ConditionType) {
		wf, err := workflows.Get(t.Context(), "app", meta.GetOptions{})
		require.NoError(t, err)

		id := wf.Status.Conditions.Index(condition)
		wf.Status.Conditions[id].LastUpdateTime = meta.NewTime(time.Now().Add(-retryInterval))

		_, err = workflows.UpdateStatus(t.Context(), wf, meta.UpdateOptions{})
		require.NoError(t, err)
	}

	// update changes the values of the workflow
	update := func(t *testing.T, values string) {
		wf, err := workflows.Get(t.Context(), "app", meta.GetOptions{})
		require.NoError(t, err)

		wf.Generation++
		wf.Spec.Values = sharedApi.Any(values)

		_, err = workflows.Update(t.Context(), wf, meta.UpdateOptions{})
		require.NoError(t, err)
	}

	// installed asserts the Installed condition
	installed := func(t *testing.T, wf *platformApi.ArangoPlatformWorkflow, status bool, message string) {
		c, ok := wf.Status.Conditions.Get(platformApi.InstalledCondition)
		require.True(t, ok)
		require.Equal(t, status, c.IsTrue())
		require.Equal(t, message, c.Message)
		require.Equal(t, util.SHA256FromStringArray(wf.Status.ChartInfo.Checksum, wf.Status.Values.SHA256()), c.Hash)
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

		installed(t, reconcile(t), true, "Release is installed")
		require.Equal(t, 3, c.installs)
		require.Zero(t, c.upgrades)
	})

	t.Run("Upgrade fails", func(t *testing.T) {
		c.err = errors.Errorf("upgrade is forbidden")
		update(t, `{"database":"b"}`)

		installed(t, reconcile(t), false, "upgrade is forbidden")
		require.Equal(t, 1, c.upgrades)

		// The release is not uninstalled after a failed upgrade
		require.Equal(t, 2, c.uninstalls)
		require.NotNil(t, c.release)
	})

	t.Run("Upgrade fails again after the interval", func(t *testing.T) {
		elapse(t, platformApi.InstalledCondition)

		installed(t, reconcile(t), false, "upgrade is forbidden")
		require.Equal(t, 2, c.upgrades)
	})

	t.Run("Changed values are upgraded without the interval", func(t *testing.T) {
		c.err = nil
		update(t, `{"database":"c"}`)

		installed(t, reconcile(t), true, "Release is installed")
		require.Equal(t, 3, c.upgrades)
		require.Equal(t, 3, c.installs)
	})

	t.Run("Upgraded once the dry run passes, without a change of the workflow", func(t *testing.T) {
		c.dryRunErr = errors.Errorf("a resource is missing")
		update(t, `{"database":"d"}`)

		wf := reconcile(t)
		require.False(t, wf.Status.Conditions.IsTrue(platformApi.ConfigurationValidCondition))
		require.False(t, wf.Status.Conditions.IsTrue(platformApi.ReadyCondition))
		require.Equal(t, 3, c.upgrades)

		c.dryRunErr = nil
		elapse(t, platformApi.ConfigurationValidCondition)

		installed(t, reconcile(t), true, "Release is installed")
		require.Equal(t, 4, c.upgrades)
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
		require.Equal(t, 4, c.upgrades)
	})

	t.Run("Ready again once the values of the release are restored", func(t *testing.T) {
		update(t, `{"other":"a"}`)
		require.False(t, reconcile(t).Status.Conditions.IsTrue(platformApi.ReadyCondition))

		update(t, `{"database":"e"}`)
		installed(t, reconcile(t), true, "Release is installed")
		require.Equal(t, 4, c.installs)
		require.Equal(t, 4, c.upgrades)
	})
}
