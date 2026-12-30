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
	"time"

	"github.com/stretchr/testify/require"
	helmRelease "helm.sh/helm/v3/pkg/release"
	apiErrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	platformApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1"
	sharedApi "github.com/arangodb/kube-arangodb/pkg/apis/shared/v1"
	"github.com/arangodb/kube-arangodb/pkg/util"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/helm"
	"github.com/arangodb/kube-arangodb/pkg/util/kclient"
)

func Test_discoverySelector(t *testing.T) {
	sel, err := labels.Parse(discoverySelector("depl-a"))
	require.NoError(t, err)

	// Matches a platform service release owned by the deployment.
	require.True(t, sel.Matches(labels.Set{
		utilConstants.HelmLabelArangoDBManaged:    "true",
		utilConstants.HelmLabelArangoDBType:       utilConstants.HelmTypeService.String(),
		utilConstants.LabelArangoDBDeploymentName: "depl-a",
	}))

	// Rejects a non-managed release.
	require.False(t, sel.Matches(labels.Set{
		utilConstants.HelmLabelArangoDBType:       utilConstants.HelmTypeService.String(),
		utilConstants.LabelArangoDBDeploymentName: "depl-a",
	}))

	// Rejects a platform-typed (non-service) release.
	require.False(t, sel.Matches(labels.Set{
		utilConstants.HelmLabelArangoDBManaged:    "true",
		utilConstants.HelmLabelArangoDBType:       utilConstants.HelmTypePlatform.String(),
		utilConstants.LabelArangoDBDeploymentName: "depl-a",
	}))

	// Rejects a release owned by a different deployment.
	require.False(t, sel.Matches(labels.Set{
		utilConstants.HelmLabelArangoDBManaged:    "true",
		utilConstants.HelmLabelArangoDBType:       utilConstants.HelmTypeService.String(),
		utilConstants.LabelArangoDBDeploymentName: "depl-b",
	}))
}

func Test_ensureDiscoveredWorkflow(t *testing.T) {
	const ns = "test"

	depl := &api.ArangoDeployment{ObjectMeta: meta.ObjectMeta{Name: "depl-a", Namespace: ns}}

	newHandler := func() *handler {
		return &handler{client: kclient.NewFakeClient().Arango()}
	}

	release := func(name, chartLabel string) *helm.Release {
		r := &helm.Release{Name: name, Labels: map[string]string{}}
		if chartLabel != "" {
			r.Labels[utilConstants.HelmLabelArangoDBChart] = chartLabel
		}
		return r
	}

	t.Run("No chart label creates a chart-less workflow", func(t *testing.T) {
		h := newHandler()

		require.NoError(t, h.ensureDiscoveredWorkflow(context.Background(), depl, release("app", "")))

		wf, err := h.client.PlatformV1().ArangoPlatformWorkflows(ns).Get(context.Background(), "app", meta.GetOptions{})
		require.NoError(t, err)
		require.Nil(t, wf.Spec.Chart)
		require.NotNil(t, wf.Spec.Deployment)
		require.Equal(t, "depl-a", wf.Spec.Deployment.GetName())
		require.Equal(t, "depl-a", wf.GetLabels()[utilConstants.LabelArangoDBDeploymentName])
		require.Equal(t, "true", wf.GetAnnotations()[utilConstants.AnnotationArangoDBDiscovered])
	})

	t.Run("The labels of the release are copied to the workflow", func(t *testing.T) {
		h := newHandler()

		r := release("app", "gral")
		r.Labels["environment"] = "dev"
		r.Labels[utilConstants.HelmLabelArangoDBManaged] = "true"
		// The name of the deployment the release is discovered for wins
		r.Labels[utilConstants.LabelArangoDBDeploymentName] = "depl-b"

		require.NoError(t, h.ensureDiscoveredWorkflow(context.Background(), depl, r))

		wf, err := h.client.PlatformV1().ArangoPlatformWorkflows(ns).Get(context.Background(), "app", meta.GetOptions{})
		require.NoError(t, err)
		require.Equal(t, map[string]string{
			"environment":                             "dev",
			utilConstants.HelmLabelArangoDBManaged:    "true",
			utilConstants.HelmLabelArangoDBChart:      "gral",
			utilConstants.LabelArangoDBDeploymentName: "depl-a",
		}, wf.GetLabels())

		// The labels of the release are not changed
		require.Equal(t, "depl-b", r.Labels[utilConstants.LabelArangoDBDeploymentName])
	})

	t.Run("Chart label without a chart CR creates a chart-less workflow", func(t *testing.T) {
		h := newHandler()

		require.NoError(t, h.ensureDiscoveredWorkflow(context.Background(), depl, release("app", "gral")))

		wf, err := h.client.PlatformV1().ArangoPlatformWorkflows(ns).Get(context.Background(), "app", meta.GetOptions{})
		require.NoError(t, err)
		require.Nil(t, wf.Spec.Chart)
	})

	t.Run("Chart label with an existing chart CR adopts the release", func(t *testing.T) {
		h := newHandler()

		_, err := h.client.PlatformV1().ArangoPlatformCharts(ns).Create(context.Background(), &platformApi.ArangoPlatformChart{
			ObjectMeta: meta.ObjectMeta{Name: "gral", Namespace: ns},
		}, meta.CreateOptions{})
		require.NoError(t, err)

		require.NoError(t, h.ensureDiscoveredWorkflow(context.Background(), depl, release("app", "gral")))

		wf, err := h.client.PlatformV1().ArangoPlatformWorkflows(ns).Get(context.Background(), "app", meta.GetOptions{})
		require.NoError(t, err)
		require.NotNil(t, wf.Spec.Chart)
		require.Equal(t, "gral", wf.Spec.Chart.GetName())

		// The release belongs to the workflow, and is upgraded as it has no hash
		require.NotNil(t, wf.Status.Release)
		require.Equal(t, "app", wf.Status.Release.Name)
		require.Empty(t, wf.Status.Release.Hash)
	})

	t.Run("Pending release without a workflow is not discovered", func(t *testing.T) {
		h := newHandler()

		r := release("app", "")
		r.Info.Status = helmRelease.StatusPendingInstall
		require.NoError(t, h.ensureDiscoveredWorkflow(context.Background(), depl, r))

		_, err := h.client.PlatformV1().ArangoPlatformWorkflows(ns).Get(context.Background(), "app", meta.GetOptions{})
		require.True(t, apiErrors.IsNotFound(err))
	})

	t.Run("Release installed by a workflow is not discovered", func(t *testing.T) {
		h := newHandler()

		r := release("app", "")
		r.Labels[utilConstants.HelmLabelArangoDBManagedBy] = utilConstants.HelmManagedByWorkflows
		require.NoError(t, h.ensureDiscoveredWorkflow(context.Background(), depl, r))

		_, err := h.client.PlatformV1().ArangoPlatformWorkflows(ns).Get(context.Background(), "app", meta.GetOptions{})
		require.True(t, apiErrors.IsNotFound(err))
	})

	t.Run("Release in the status of an existing workflow", func(t *testing.T) {
		known := &platformApi.ArangoPlatformWorkflowStatusRelease{Name: "app", Version: 7, Hash: "hash"}

		for name, tc := range map[string]struct {
			deployment string
			created    time.Time
			deleted    bool

			// existing is a release which was not installed by a workflow
			existing    bool
			labels      map[string]string
			annotations map[string]string

			release *platformApi.ArangoPlatformWorkflowStatusRelease

			expected *platformApi.ArangoPlatformWorkflowStatusRelease
		}{
			"Missing": {
				deployment: "depl-a",
				created:    time.Now().Add(-discoveryWorkflowAge),
				expected:   &platformApi.ArangoPlatformWorkflowStatusRelease{Name: "app"},
			},
			"Missing, the workflow was created by the discovery": {
				deployment:  "depl-a",
				existing:    true,
				annotations: map[string]string{utilConstants.AnnotationArangoDBDiscovered: "true"},
				expected:    &platformApi.ArangoPlatformWorkflowStatusRelease{Name: "app"},
			},
			"Release does not belong to the workflow": {deployment: "depl-a", existing: true},
			"Release does not belong to the workflow, which has the labels of the control plane": {
				deployment: "depl-a",
				existing:   true,
				labels: map[string]string{
					utilConstants.HelmLabelArangoDBManaged:   "true",
					utilConstants.HelmLabelArangoDBType:      utilConstants.HelmTypeService.String(),
					utilConstants.HelmLabelArangoDBManagedBy: utilConstants.HelmManagedByWorkflows,
				},
			},
			"Known":                     {deployment: "depl-a", release: known, expected: known},
			"Workflow was just created": {deployment: "depl-a", created: time.Now()},
			"Workflow is being removed": {deployment: "depl-a", deleted: true},
			"Another deployment":        {deployment: "depl-b"},
		} {
			t.Run(name, func(t *testing.T) {
				h := newHandler()

				wf := &platformApi.ArangoPlatformWorkflow{
					ObjectMeta: meta.ObjectMeta{Name: "app", Namespace: ns, CreationTimestamp: meta.NewTime(tc.created), Labels: tc.labels, Annotations: tc.annotations},
					Spec:       platformApi.ArangoPlatformWorkflowSpec{Deployment: &sharedApi.Object{Name: tc.deployment}},
					Status:     platformApi.ArangoPlatformWorkflowStatus{Release: tc.release},
				}
				if tc.deleted {
					wf.DeletionTimestamp = util.NewType(meta.Now())
					wf.Finalizers = []string{platformApi.FinalizerArangoPlatformWorkflowRelease}
				}

				_, err := h.client.PlatformV1().ArangoPlatformWorkflows(ns).Create(context.Background(), wf, meta.CreateOptions{})
				require.NoError(t, err)

				r := release("app", "")
				if !tc.existing {
					r.Labels[utilConstants.HelmLabelArangoDBManagedBy] = utilConstants.HelmManagedByWorkflows
				}
				require.NoError(t, h.ensureDiscoveredWorkflow(context.Background(), depl, r))

				wf, err = h.client.PlatformV1().ArangoPlatformWorkflows(ns).Get(context.Background(), "app", meta.GetOptions{})
				require.NoError(t, err)
				require.Equal(t, tc.expected, wf.Status.Release)
			})
		}
	})

	t.Run("Existing workflow is left untouched", func(t *testing.T) {
		h := newHandler()

		_, err := h.client.PlatformV1().ArangoPlatformWorkflows(ns).Create(context.Background(), &platformApi.ArangoPlatformWorkflow{
			ObjectMeta: meta.ObjectMeta{Name: "app", Namespace: ns},
		}, meta.CreateOptions{})
		require.NoError(t, err)

		// Even with a resolvable chart label, an existing workflow must not be modified.
		_, err = h.client.PlatformV1().ArangoPlatformCharts(ns).Create(context.Background(), &platformApi.ArangoPlatformChart{
			ObjectMeta: meta.ObjectMeta{Name: "gral", Namespace: ns},
		}, meta.CreateOptions{})
		require.NoError(t, err)

		require.NoError(t, h.ensureDiscoveredWorkflow(context.Background(), depl, release("app", "gral")))

		wf, err := h.client.PlatformV1().ArangoPlatformWorkflows(ns).Get(context.Background(), "app", meta.GetOptions{})
		require.NoError(t, err)
		require.Nil(t, wf.Spec.Chart)
	})
}
