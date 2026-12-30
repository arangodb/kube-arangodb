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
	"github.com/arangodb/kube-arangodb/pkg/operatorV2/event"
	"github.com/arangodb/kube-arangodb/pkg/util"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/helm"
	"github.com/arangodb/kube-arangodb/pkg/util/kclient"
)

// helmReleases is a Helm client which only knows the release it is given
type helmReleases struct {
	helm.Client

	release *helm.Release

	uninstalled []string
}

func (h *helmReleases) Status(context.Context, string, ...util.Mod[action.Status]) (*helm.Release, error) {
	return h.release, nil
}

func (h *helmReleases) Uninstall(_ context.Context, name string, _ ...util.Mod[action.Uninstall]) (*helm.UninstallRelease, error) {
	h.uninstalled = append(h.uninstalled, name)

	return nil, nil
}

func Test_Finalizer(t *testing.T) {
	release := &platformApi.ArangoPlatformWorkflowStatusRelease{Name: "app", Version: 1}

	// live returns the release as Helm has it, with the given labels changed
	live := func(mods ...string) *helm.Release {
		r := &helm.Release{Name: "app", Version: 1, Labels: map[string]string{
			utilConstants.HelmLabelArangoDBManaged:    "true",
			utilConstants.LabelArangoDBDeploymentName: "deployment",
		}}

		for id := 0; id+1 < len(mods); id += 2 {
			r.Labels[mods[id]] = mods[id+1]
		}

		return r
	}

	for name, tc := range map[string]struct {
		chart   *sharedApi.Object
		release *platformApi.ArangoPlatformWorkflowStatusRelease

		// live is the release Helm has
		live *helm.Release

		uninstalled bool
	}{
		"With a chart": {
			chart:       &sharedApi.Object{Name: "chart"},
			release:     release,
			live:        live(),
			uninstalled: true,
		},
		"With a chart, without the release": {
			chart: &sharedApi.Object{Name: "chart"},
			live:  live(),
		},
		"Without a chart": {
			release:     release,
			live:        live(),
			uninstalled: true,
		},
		"Without a chart and the release": {
			live: live(),
		},
		"Release is gone": {
			chart:   &sharedApi.Object{Name: "chart"},
			release: release,
		},
		"Release was replaced by one which is not managed": {
			chart:   &sharedApi.Object{Name: "chart"},
			release: release,
			live:    live(utilConstants.HelmLabelArangoDBManaged, "false"),
		},
		"Release was replaced by one of another deployment": {
			chart:   &sharedApi.Object{Name: "chart"},
			release: release,
			live:    live(utilConstants.LabelArangoDBDeploymentName, "other"),
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := &helmReleases{release: tc.live}

			client := kclient.NewFakeClient()

			finalizer, err := (&handler{
				helm:          h,
				eventRecorder: event.NewEventRecorder("mock", client.Kubernetes()).NewInstance(Group(), Version(), Kind()),
			}).finalizer(context.Background(), &platformApi.ArangoPlatformWorkflow{
				ObjectMeta: meta.ObjectMeta{
					Name:       "app",
					Namespace:  "test",
					Finalizers: []string{platformApi.FinalizerArangoPlatformWorkflowRelease},
				},
				Spec: platformApi.ArangoPlatformWorkflowSpec{Chart: tc.chart},
				Status: platformApi.ArangoPlatformWorkflowStatus{
					Deployment: &sharedApi.Object{Name: "deployment"},
					Release:    tc.release,
				},
			})
			require.NoError(t, err)

			// The finalizer is removed in each case, so the workflow can go
			require.Equal(t, platformApi.FinalizerArangoPlatformWorkflowRelease, finalizer)

			if tc.uninstalled {
				require.Equal(t, []string{"app"}, h.uninstalled)
			} else {
				require.Empty(t, h.uninstalled)
			}
		})
	}
}
