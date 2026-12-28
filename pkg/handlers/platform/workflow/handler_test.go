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
	"io"
	"testing"

	"github.com/stretchr/testify/require"
	"helm.sh/helm/v3/pkg/action"
	"helm.sh/helm/v3/pkg/chartutil"
	helmFake "helm.sh/helm/v3/pkg/kube/fake"
	helmRelease "helm.sh/helm/v3/pkg/release"
	"helm.sh/helm/v3/pkg/storage"
	"helm.sh/helm/v3/pkg/storage/driver"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8sTesting "k8s.io/client-go/testing"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	platformApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1"
	sharedApi "github.com/arangodb/kube-arangodb/pkg/apis/shared/v1"
	platform "github.com/arangodb/kube-arangodb/pkg/handlers/platform"
	"github.com/arangodb/kube-arangodb/pkg/handlers/platform/chart"
	operator "github.com/arangodb/kube-arangodb/pkg/operatorV2"
	"github.com/arangodb/kube-arangodb/pkg/operatorV2/event"
	"github.com/arangodb/kube-arangodb/pkg/operatorV2/operation"
	"github.com/arangodb/kube-arangodb/pkg/util"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/helm"
	"github.com/arangodb/kube-arangodb/pkg/util/kclient"
	"github.com/arangodb/kube-arangodb/pkg/util/tests"
	"github.com/arangodb/kube-arangodb/pkg/util/tests/suite"
)

// fakeHelm runs the Helm actions on the Secrets of the fake client, because Helm checks and merges the labels.
type fakeHelm struct {
	helm.Client

	config *action.Configuration
}

func (f *fakeHelm) Status(_ context.Context, name string, _ ...util.Mod[action.Status]) (*helm.Release, error) {
	r, err := f.config.Releases.Last(name)
	if err != nil {
		if errors.Is(err, driver.ErrReleaseNotFound) {
			return nil, nil
		}
		return nil, err
	}

	return &helm.Release{Name: r.Name, Version: r.Version, Labels: r.Labels, Info: helm.ReleaseInfo{Status: r.Info.Status}}, nil
}

func (f *fakeHelm) Install(ctx context.Context, chart helm.Chart, values helm.Values, mods ...util.Mod[action.Install]) (*helm.Release, error) {
	act := action.NewInstall(f.config)
	util.ApplyMods(act, mods...)

	c, err := chart.Get()
	if err != nil {
		return nil, err
	}

	v, err := values.Marshal()
	if err != nil {
		return nil, err
	}

	if _, err := act.RunWithContext(ctx, c.Chart(), v); err != nil {
		return nil, err
	}

	return f.Status(ctx, act.ReleaseName)
}

func (f *fakeHelm) Upgrade(ctx context.Context, name string, chart helm.Chart, values helm.Values, mods ...util.Mod[action.Upgrade]) (*helm.UpgradeResponse, error) {
	act := action.NewUpgrade(f.config)
	util.ApplyMods(act, mods...)

	c, err := chart.Get()
	if err != nil {
		return nil, err
	}

	v, err := values.Marshal()
	if err != nil {
		return nil, err
	}

	if _, err := act.RunWithContext(ctx, name, c.Chart(), v); err != nil {
		return nil, err
	}

	return &helm.UpgradeResponse{}, nil
}

func newFakeHandler(t *testing.T) (*handler, *fakeHelm, kclient.Client) {
	client := kclient.NewFakeClient()
	op := operator.NewOperator("mock", tests.FakeNamespace, util.Image{Image: "mock"})
	recorder := event.NewEventRecorder("mock", client.Kubernetes())

	h := &fakeHelm{config: &action.Configuration{
		Releases:     storage.Init(driver.NewSecrets(client.Kubernetes().CoreV1().Secrets(tests.FakeNamespace))),
		KubeClient:   &helmFake.PrintingKubeClient{Out: io.Discard},
		Capabilities: chartutil.DefaultCapabilities,
		Log:          func(string, ...any) {},
	}}

	depl := tests.NewMetaObject[*api.ArangoDeployment](t, tests.FakeNamespace, "depl")
	c := tests.NewMetaObject[*platformApi.ArangoPlatformChart](t, tests.FakeNamespace, "secret", func(t *testing.T, obj *platformApi.ArangoPlatformChart) {
		obj.Spec.Definition = suite.GetChart(t, "secret", "1.0.0")
	})
	tests.CreateObjects(t, client.Kubernetes(), client.Arango(), &depl, &c)
	require.NoError(t, tests.Handle(chart.Handler(op, recorder, client), tests.NewItem(t, operation.Update, c)))

	return &handler{
		client:        client.Arango(),
		kubeClient:    client.Kubernetes(),
		eventRecorder: recorder.NewInstance(Group(), Version(), Kind()),
		operator:      op,
		helm:          h,
		Cache:         platform.NewCache(0),
	}, h, client
}

func createWorkflow(t *testing.T, client kclient.Client, labels map[string]string) {
	_, err := client.Arango().PlatformV1().ArangoPlatformWorkflows(tests.FakeNamespace).Create(context.Background(), &platformApi.ArangoPlatformWorkflow{
		ObjectMeta: meta.ObjectMeta{Name: "app", Namespace: tests.FakeNamespace, Labels: labels},
		Spec: platformApi.ArangoPlatformWorkflowSpec{
			Deployment: &sharedApi.Object{Name: "depl"},
			Chart:      &sharedApi.Object{Name: "secret"},
		},
	}, meta.CreateOptions{})
	require.NoError(t, err)
}

func updateWorkflow(t *testing.T, client kclient.Client, mod func(obj *platformApi.ArangoPlatformWorkflow)) {
	wf := getWorkflow(t, client)
	mod(wf)
	_, err := client.Arango().PlatformV1().ArangoPlatformWorkflows(tests.FakeNamespace).Update(context.Background(), wf, meta.UpdateOptions{})
	require.NoError(t, err)
}

func getWorkflow(t *testing.T, client kclient.Client) *platformApi.ArangoPlatformWorkflow {
	wf, err := client.Arango().PlatformV1().ArangoPlatformWorkflows(tests.FakeNamespace).Get(context.Background(), "app", meta.GetOptions{})
	require.NoError(t, err)
	return wf
}

func reconcile(h *handler) error {
	return tests.Handle(h, operation.Item{
		ItemGVK:   operation.ItemGVK{Group: Group(), Version: Version(), Kind: Kind()},
		Operation: operation.Update,
		ItemName:  operation.ItemName{Namespace: tests.FakeNamespace, Name: "app"},
	})
}

func operatorLabels(extra map[string]string) map[string]string {
	return util.MergeMaps(true, map[string]string{
		utilConstants.LabelArangoDBDeploymentName: "depl",
		utilConstants.HelmLabelArangoDBManaged:    "true",
		utilConstants.HelmLabelArangoDBDeployment: "depl",
		utilConstants.HelmLabelArangoDBChart:      "secret",
		utilConstants.HelmLabelArangoDBType:       "service",
	}, extra)
}

func Test_ReleaseLabels_Install(t *testing.T) {
	for name, tc := range map[string]struct {
		workflow, release map[string]string
	}{
		"Labels of the SchedulerV2 request are kept": {
			workflow: map[string]string{
				utilConstants.LabelArangoDBDeploymentName: "depl",
				utilConstants.HelmLabelArangoDBService:    "owner",
				"environment":                             "dev",
			},
			release: operatorLabels(map[string]string{
				utilConstants.HelmLabelArangoDBService: "owner",
				"environment":                          "dev",
			}),
		},
		"Labels of the operator win": {
			workflow: map[string]string{
				utilConstants.LabelArangoDBDeploymentName: "other",
				utilConstants.HelmLabelArangoDBManaged:    "false",
				utilConstants.HelmLabelArangoDBDeployment: "other",
				utilConstants.HelmLabelArangoDBChart:      "other",
				utilConstants.HelmLabelArangoDBType:       "platform",
			},
			release: operatorLabels(nil),
		},
		"Labels reserved by Helm are dropped": {
			workflow: map[string]string{
				utilConstants.LabelArangoDBDeploymentName: "depl",
				"name":        "x",
				"owner":       "x",
				"status":      "x",
				"version":     "x",
				"createdAt":   "x",
				"modifiedAt":  "x",
				"environment": "dev",
			},
			release: operatorLabels(map[string]string{"environment": "dev"}),
		},
		"Labels of a workflow not created by SchedulerV2 are ignored": {
			workflow: map[string]string{
				"app.kubernetes.io/instance": "gitops",
				"name":                       "x",
			},
			release: operatorLabels(nil),
		},
		"No labels": {
			release: operatorLabels(nil),
		},
	} {
		t.Run(name, func(t *testing.T) {
			h, hm, client := newFakeHandler(t)

			createWorkflow(t, client, tc.workflow)
			require.NoError(t, reconcile(h))

			release, err := hm.config.Releases.Get("app", 1)
			require.NoError(t, err)
			require.Equal(t, tc.release, release.Labels)
			require.True(t, getWorkflow(t, client).Status.Conditions.IsTrue(platformApi.ReadyCondition))
		})
	}
}

func Test_ReleaseLabels_InstallRetry(t *testing.T) {
	h, hm, client := newFakeHandler(t)

	broken := true
	client.Kubernetes().(*fake.Clientset).PrependReactor("create", "secrets", func(k8sTesting.Action) (bool, runtime.Object, error) {
		if broken {
			return true, nil, errors.Errorf("no storage")
		}
		return false, nil, nil
	})

	createWorkflow(t, client, map[string]string{
		utilConstants.LabelArangoDBDeploymentName: "depl",
		"environment": "dev",
	})

	require.EqualError(t, reconcile(h), "create: failed to create: no storage")
	require.Nil(t, getWorkflow(t, client).Status.Release)

	broken = false
	require.NoError(t, reconcile(h))

	release, err := hm.config.Releases.Get("app", 1)
	require.NoError(t, err)
	require.Equal(t, operatorLabels(map[string]string{"environment": "dev"}), release.Labels)
}

func Test_ReleaseLabels_Upgrade(t *testing.T) {
	h, hm, client := newFakeHandler(t)

	createWorkflow(t, client, map[string]string{
		utilConstants.LabelArangoDBDeploymentName: "depl",
		"environment": "dev",
		"team":        "a",
	})
	require.NoError(t, reconcile(h))

	check := func(t *testing.T, version int, labels map[string]string) {
		require.NoError(t, reconcile(h))

		_, err := hm.config.Releases.Get("app", version+1)
		require.ErrorIs(t, err, driver.ErrReleaseNotFound)

		release, err := hm.config.Releases.Get("app", version)
		require.NoError(t, err)
		require.Equal(t, helmRelease.StatusDeployed, release.Info.Status)
		require.Equal(t, labels, release.Labels)
	}

	t.Run("A changed label alone does not upgrade", func(t *testing.T) {
		updateWorkflow(t, client, func(obj *platformApi.ArangoPlatformWorkflow) {
			obj.Labels = map[string]string{
				utilConstants.LabelArangoDBDeploymentName: "depl",
				"environment": "prod",
			}
		})

		check(t, 1, operatorLabels(map[string]string{"environment": "dev", "team": "a"}))
	})

	t.Run("The next upgrade takes the changed label and keeps the others", func(t *testing.T) {
		updateWorkflow(t, client, func(obj *platformApi.ArangoPlatformWorkflow) {
			obj.Spec.Values = sharedApi.NewAnyT(t, suite.ConfigMapInput{Data: "new"})
		})

		check(t, 2, operatorLabels(map[string]string{"environment": "prod", "team": "a"}))
	})

	t.Run("The retry of a failed release takes the changed label", func(t *testing.T) {
		updateWorkflow(t, client, func(obj *platformApi.ArangoPlatformWorkflow) {
			obj.Labels["environment"] = "test"
		})

		release, err := hm.config.Releases.Last("app")
		require.NoError(t, err)
		release.SetStatus(helmRelease.StatusFailed, "failed")
		require.NoError(t, hm.config.Releases.Update(release))

		check(t, 3, operatorLabels(map[string]string{"environment": "test", "team": "a"}))
	})
}
