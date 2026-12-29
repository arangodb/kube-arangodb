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
	"testing"

	"github.com/stretchr/testify/require"
	"helm.sh/helm/v3/pkg/action"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	platformApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1"
	sharedApi "github.com/arangodb/kube-arangodb/pkg/apis/shared/v1"
	operator "github.com/arangodb/kube-arangodb/pkg/operatorV2"
	"github.com/arangodb/kube-arangodb/pkg/operatorV2/operation"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/helm"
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

	run := func(t *testing.T, executed, changed bool) sharedApi.Condition {
		runs := c.runs

		got, err := h.HandleConfiguration(t.Context(), operation.Item{}, extension, status, nil, nil)
		require.Equal(t, changed, got)
		if changed {
			require.True(t, operator.IsReconcile(err))
		} else {
			require.NoError(t, err)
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

	t.Run("Invalid, same error", func(t *testing.T) {
		require.False(t, run(t, true, false).IsTrue())
	})

	t.Run("Invalid, same error in another order", func(t *testing.T) {
		c.err = errors.Errorf("chart:\n- b is required\n- a is required")

		require.False(t, run(t, true, false).IsTrue())
	})

	t.Run("Invalid, another error", func(t *testing.T) {
		c.err = errors.Errorf("chart:\n- b is required")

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

		require.True(t, run(t, true, true).IsTrue())
		require.True(t, c.install.IsUpgrade)
	})
}
