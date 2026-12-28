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
	"github.com/arangodb/kube-arangodb/pkg/util"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/helm"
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
	workflow := func(chart bool, mods ...func(in *platformApi.ArangoPlatformWorkflow)) *platformApi.ArangoPlatformWorkflow {
		wf := &platformApi.ArangoPlatformWorkflow{
			ObjectMeta: meta.ObjectMeta{
				Name:       "app",
				Namespace:  "test",
				Finalizers: []string{platformApi.FinalizerArangoPlatformWorkflowRelease},
			},
			Spec: platformApi.ArangoPlatformWorkflowSpec{
				Deployment: &sharedApi.Object{Name: "depl-a"},
			},
			Status: platformApi.ArangoPlatformWorkflowStatus{
				Deployment: &sharedApi.Object{Name: "depl-a"},
			},
		}

		if chart {
			wf.Spec.Chart = &sharedApi.Object{Name: "chart"}
		}

		for _, mod := range mods {
			mod(wf)
		}

		return wf
	}

	release := func(managed bool, deployment string) *helm.Release {
		r := &helm.Release{Name: "app", Labels: map[string]string{}}

		if managed {
			r.Labels[utilConstants.HelmLabelArangoDBManaged] = "true"
		}

		if deployment != "" {
			r.Labels[utilConstants.LabelArangoDBDeploymentName] = deployment
		}

		return r
	}

	for name, tc := range map[string]struct {
		workflow *platformApi.ArangoPlatformWorkflow
		release  *helm.Release

		uninstalled bool
	}{
		"With a chart": {
			workflow:    workflow(true),
			release:     release(true, "depl-a"),
			uninstalled: true,
		},
		"With a chart, without the release": {
			workflow:    workflow(true),
			uninstalled: true,
		},
		"Discovered": {
			workflow:    workflow(false),
			release:     release(true, "depl-a"),
			uninstalled: true,
		},
		"Discovered, the deployment is not in the status yet": {
			workflow: workflow(false, func(in *platformApi.ArangoPlatformWorkflow) {
				in.Status.Deployment = nil
			}),
			release:     release(true, "depl-a"),
			uninstalled: true,
		},
		"Discovered, without the release": {
			workflow: workflow(false),
		},
		"Discovered, the release is not managed": {
			workflow: workflow(false),
			release:  release(false, "depl-a"),
		},
		"Discovered, the release is of another deployment": {
			workflow: workflow(false),
			release:  release(true, "depl-b"),
		},
		"Discovered, the release is of no deployment": {
			workflow: workflow(false),
			release:  release(true, ""),
		},
		"Discovered, the workflow is of no deployment": {
			workflow: workflow(false, func(in *platformApi.ArangoPlatformWorkflow) {
				in.Spec.Deployment = nil
				in.Status.Deployment = nil
			}),
			release: release(true, ""),
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := &helmReleases{release: tc.release}

			finalizer, err := (&handler{helm: h}).finalizer(context.Background(), tc.workflow)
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
