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
	release := &platformApi.ArangoPlatformWorkflowStatusRelease{Name: "app", Version: 1}

	for name, tc := range map[string]struct {
		created *bool
		release *platformApi.ArangoPlatformWorkflowStatusRelease

		uninstalled bool
	}{
		"Created": {
			created:     util.NewType(true),
			release:     release,
			uninstalled: true,
		},
		"Created, without the release in the status": {
			created:     util.NewType(true),
			uninstalled: true,
		},
		"Existed before": {
			created: util.NewType(false),
			release: release,
		},
		"Never installed": {},
		"Installed before the field was introduced": {
			release:     release,
			uninstalled: true,
		},
	} {
		for chart, ref := range map[string]*sharedApi.Object{
			"with a chart":    {Name: "chart"},
			"without a chart": nil,
		} {
			t.Run(name+", "+chart, func(t *testing.T) {
				h := &helmReleases{}

				finalizer, err := (&handler{helm: h}).finalizer(context.Background(), &platformApi.ArangoPlatformWorkflow{
					ObjectMeta: meta.ObjectMeta{
						Name:       "app",
						Namespace:  "test",
						Finalizers: []string{platformApi.FinalizerArangoPlatformWorkflowRelease},
					},
					Spec:   platformApi.ArangoPlatformWorkflowSpec{Chart: ref},
					Status: platformApi.ArangoPlatformWorkflowStatus{Created: tc.created, Release: tc.release},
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
}
