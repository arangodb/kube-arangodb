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

package service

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
	"github.com/arangodb/kube-arangodb/pkg/util"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/helm"
	"github.com/arangodb/kube-arangodb/pkg/util/kclient"
)

// platformValuesKey is the section of the values the operator adds to each release
const platformValuesKey = "arangodb_platform"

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

// serviceEnv handles the service app of the chart in a fake cluster
type serviceEnv struct {
	h *handler

	// reconcile handles the service until it settles
	reconcile func(t *testing.T) *platformApi.ArangoPlatformService

	// elapse moves the last attempt to the past
	elapse func(t *testing.T, condition sharedApi.ConditionType)

	// update changes the values of the service
	update func(t *testing.T, values string)
}

func newServiceEnv(t *testing.T, c *helmInstalls) serviceEnv {
	var e serviceEnv

	const ns = "test"

	client := kclient.NewFakeClient()
	services := client.Arango().PlatformV1().ArangoPlatformServices(ns)

	// As the API server does, refuse an update of an outdated object, which the fake client accepts
	fakeClient, ok := client.Arango().(*fakeClientSet.Clientset)
	require.True(t, ok)
	fakeClient.PrependReactor("update", "arangoplatformservices", func(a clientgoTesting.Action) (bool, runtime.Object, error) {
		svc := a.(clientgoTesting.UpdateAction).GetObject().(*platformApi.ArangoPlatformService)

		obj, err := fakeClient.Tracker().Get(a.GetResource(), a.GetNamespace(), svc.GetName())
		if err != nil {
			return true, nil, err
		}

		current := obj.(*platformApi.ArangoPlatformService).GetResourceVersion()
		if svc.GetResourceVersion() != current {
			return true, nil, apiErrors.NewConflict(a.GetResource().GroupResource(), svc.GetName(), errors.Errorf("outdated"))
		}

		version, _ := strconv.Atoi(current)
		svc.SetResourceVersion(strconv.Itoa(version + 1))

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

	_, err = services.Create(t.Context(), &platformApi.ArangoPlatformService{
		ObjectMeta: meta.ObjectMeta{Name: "app", Namespace: ns, Generation: 1},
		Spec: platformApi.ArangoPlatformServiceSpec{
			Deployment: &sharedApi.Object{Name: "deployment"},
			Chart:      &sharedApi.Object{Name: "chart"},
		},
	}, meta.CreateOptions{})
	require.NoError(t, err)

	e.reconcile = func(t *testing.T) *platformApi.ArangoPlatformService {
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

		svc, err := services.Get(t.Context(), "app", meta.GetOptions{})
		require.NoError(t, err)
		return svc
	}

	e.elapse = func(t *testing.T, condition sharedApi.ConditionType) {
		svc, err := services.Get(t.Context(), "app", meta.GetOptions{})
		require.NoError(t, err)

		id := svc.Status.Conditions.Index(condition)
		svc.Status.Conditions[id].LastUpdateTime = meta.NewTime(time.Now().Add(-retryInterval))

		_, err = services.UpdateStatus(t.Context(), svc, meta.UpdateOptions{})
		require.NoError(t, err)
	}

	e.update = func(t *testing.T, values string) {
		svc, err := services.Get(t.Context(), "app", meta.GetOptions{})
		require.NoError(t, err)

		svc.Generation++
		svc.Spec.Values = sharedApi.Any(values)

		_, err = services.Update(t.Context(), svc, meta.UpdateOptions{})
		require.NoError(t, err)
	}

	return e
}

func Test_Release_Retry(t *testing.T) {
	c := &helmInstalls{}
	e := newServiceEnv(t, c)
	reconcile, elapse, update := e.reconcile, e.elapse, e.update

	// requested returns the values the release of the service should have
	requested := func(t *testing.T, svc *platformApi.ArangoPlatformService) sharedApi.Any {
		values, err := requestedValues(svc, &svc.Status, &api.ArangoDeployment{ObjectMeta: meta.ObjectMeta{Name: "deployment"}})
		require.NoError(t, err)
		return values
	}

	// deployed asserts that the status has the values of the release, with the given database
	deployed := func(t *testing.T, svc *platformApi.ArangoPlatformService, database string) {
		require.JSONEq(t, string(c.release.Values), string(svc.Status.Values))

		values, err := helm.Values(svc.Status.Values).Marshal()
		require.NoError(t, err)
		require.Equal(t, database, values["database"])
		require.Contains(t, values, platformValuesKey)
	}

	// installed asserts the Installed condition
	installed := func(t *testing.T, svc *platformApi.ArangoPlatformService, status bool, message string) {
		c, ok := svc.Status.Conditions.Get(platformApi.InstalledCondition)
		require.True(t, ok)
		require.Equal(t, status, c.IsTrue())
		require.Equal(t, message, c.Message)
		require.Equal(t, util.SHA256FromStringArray(svc.Status.ChartInfo.Checksum, requested(t, svc).SHA256()), c.Hash)
		require.NotNil(t, c.Revision)
		require.Equal(t, svc.GetGeneration(), *c.Revision)
		require.Equal(t, status, svc.Status.Conditions.IsTrue(platformApi.ReadyCondition))
	}

	t.Run("Invalid", func(t *testing.T) {
		svc := reconcile(t)

		require.False(t, svc.Status.Conditions.IsTrue(platformApi.ReadyCondition))
		_, ok := svc.Status.Conditions.Get(platformApi.InstalledCondition)
		require.False(t, ok)
		require.Equal(t, 1, c.dryRuns)
		require.Zero(t, c.installs)

		// There is no release yet, so the requested values are set
		require.Equal(t, requested(t, svc), svc.Status.Values)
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

		svc := reconcile(t)
		installed(t, svc, true, "Release is installed")
		require.Equal(t, 3, c.installs)
		require.Zero(t, c.upgrades)
		deployed(t, svc, "a")
	})

	t.Run("Refused values keep the ones of the release in the status", func(t *testing.T) {
		update(t, `{"other":"a"}`)

		svc := reconcile(t)
		require.False(t, svc.Status.Conditions.IsTrue(platformApi.ConfigurationValidCondition))
		require.EqualValues(t, 1, svc.Status.Release.Version)
		require.Zero(t, c.upgrades)
		deployed(t, svc, "a")
	})

	t.Run("Upgrade fails", func(t *testing.T) {
		c.err = errors.Errorf("upgrade is forbidden")
		update(t, `{"database":"b"}`)

		svc := reconcile(t)
		installed(t, svc, false, "upgrade is forbidden")
		require.Equal(t, 1, c.upgrades)
		deployed(t, svc, "a")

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

		svc := reconcile(t)
		installed(t, svc, false, "upgrade is forbidden")
		require.Equal(t, 4, c.upgrades)
		require.Equal(t, 4, c.rollbacks)
		require.Equal(t, helmRelease.StatusDeployed, c.release.Info.Status)
		deployed(t, svc, "a")
	})

	t.Run("Changed values are upgraded without the interval", func(t *testing.T) {
		c.err = nil
		update(t, `{"database":"c"}`)

		svc := reconcile(t)
		installed(t, svc, true, "Release is installed")
		deployed(t, svc, "c")
		require.Equal(t, 5, c.upgrades)
		require.Equal(t, 3, c.installs)
	})

	t.Run("Upgraded once the dry run passes, without a change of the service", func(t *testing.T) {
		c.dryRunErr = errors.Errorf("a resource is missing")
		update(t, `{"database":"d"}`)

		svc := reconcile(t)
		require.False(t, svc.Status.Conditions.IsTrue(platformApi.ConfigurationValidCondition))
		require.False(t, svc.Status.Conditions.IsTrue(platformApi.ReadyCondition))
		require.Equal(t, 5, c.upgrades)

		c.dryRunErr = nil
		elapse(t, platformApi.ConfigurationValidCondition)

		installed(t, reconcile(t), true, "Release is installed")
		require.Equal(t, 6, c.upgrades)
	})

	t.Run("Installed once the dry run passes, without a change of the service", func(t *testing.T) {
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

// Test_Release_Recovery checks how a release, whose last action was interrupted, is recovered
func Test_Release_Recovery(t *testing.T) {
	// install installs the release of the service
	install := func(t *testing.T) (serviceEnv, *helmInstalls) {
		c := &helmInstalls{}
		e := newServiceEnv(t, c)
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

			svc := e.reconcile(t)
			require.Equal(t, 1, c.uninstalls)
			require.Equal(t, 2, c.installs)
			require.Zero(t, c.upgrades)
			require.True(t, svc.Status.Conditions.IsTrue(platformApi.ReadyCondition))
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

			svc := e.reconcile(t)
			require.Equal(t, []int{1}, c.rollbackVersions)
			require.Equal(t, helmRelease.StatusDeployed, c.release.Info.Status)
			require.True(t, svc.Status.Conditions.IsTrue(platformApi.ReadyCondition))
		})
	}
}

// Test_Release_Import checks which existing releases the service takes over, and which ones it uninstalls
func Test_Release_Import(t *testing.T) {
	// existing is a release which was installed before the service was created
	existing := func(managed bool) *helm.Release {
		release := &helm.Release{
			Name:    "app",
			Version: 1,
			Labels:  map[string]string{},
			Values:  helm.Values(`{"database":"existing"}`),
			Info:    helm.ReleaseInfo{Status: helmRelease.StatusDeployed},
		}

		if managed {
			release.Labels[utilConstants.HelmLabelArangoDBManaged] = "true"
		}

		return release
	}

	// remove runs the finalizer of the service, and tells if the release was uninstalled
	remove := func(t *testing.T, e serviceEnv, c *helmInstalls, svc *platformApi.ArangoPlatformService) bool {
		uninstalls := c.uninstalls

		svc = svc.DeepCopy()
		svc.Finalizers = []string{platformApi.FinalizerArangoPlatformServiceRelease}

		finalizer, err := e.h.finalizer(t.Context(), svc)
		require.NoError(t, err)
		require.Equal(t, platformApi.FinalizerArangoPlatformServiceRelease, finalizer)

		return c.uninstalls > uninstalls
	}

	t.Run("Installed", func(t *testing.T) {
		c := &helmInstalls{}
		e := newServiceEnv(t, c)
		e.update(t, `{"database":"a"}`)

		svc := e.reconcile(t)
		require.True(t, svc.Status.Conditions.IsTrue(platformApi.InstalledCondition))
		require.Equal(t, "true", c.release.Labels[utilConstants.HelmLabelArangoDBManaged])
		require.Equal(t, utilConstants.HelmManagedByServices, c.release.Labels[utilConstants.HelmLabelArangoDBManagedBy])
		require.True(t, remove(t, e, c, svc))
	})

	t.Run("Release which is managed by the platform is taken over as it is", func(t *testing.T) {
		c := &helmInstalls{release: existing(true)}
		e := newServiceEnv(t, c)
		e.update(t, `{"database":"a"}`)

		svc := e.reconcile(t)
		require.NotNil(t, svc.Status.Release)
		require.Zero(t, c.installs+c.upgrades+c.uninstalls)
		require.True(t, svc.Status.Conditions.IsTrue(platformApi.ReadyCondition))
		require.True(t, remove(t, e, c, svc))
	})

	t.Run("Release which is not managed by the platform is left", func(t *testing.T) {
		c := &helmInstalls{release: existing(false)}
		e := newServiceEnv(t, c)
		e.update(t, `{"database":"a"}`)

		svc := e.reconcile(t)

		condition, ok := svc.Status.Conditions.Get(platformApi.ConfigurationValidCondition)
		require.True(t, ok)
		require.False(t, condition.IsTrue())
		require.Contains(t, condition.Message, "cannot re-use a name that is still in use")

		require.Nil(t, svc.Status.Release)
		require.Zero(t, c.dryRuns+c.installs+c.upgrades)
		require.False(t, remove(t, e, c, svc))
		require.Equal(t, existing(false), c.release)
	})

	t.Run("Release which was replaced by one which is not managed is left", func(t *testing.T) {
		c := &helmInstalls{}
		e := newServiceEnv(t, c)
		e.update(t, `{"database":"a"}`)

		svc := e.reconcile(t)
		require.NotNil(t, svc.Status.Release)

		c.release = existing(false)
		require.False(t, remove(t, e, c, svc))
		require.Equal(t, existing(false), c.release)
	})

	t.Run("Release which is gone", func(t *testing.T) {
		c := &helmInstalls{}
		e := newServiceEnv(t, c)
		e.update(t, `{"database":"a"}`)

		svc := e.reconcile(t)

		c.release = nil
		require.False(t, remove(t, e, c, svc))
	})

	t.Run("Install fails, as another release was installed at the same time", func(t *testing.T) {
		c := &helmInstalls{err: errors.Errorf("cannot re-use a name that is still in use"), concurrent: existing(false)}
		e := newServiceEnv(t, c)
		e.update(t, `{"database":"a"}`)

		svc := e.reconcile(t)
		require.Equal(t, 1, c.installs)
		require.Zero(t, c.uninstalls)
		require.Nil(t, svc.Status.Release)
		require.False(t, remove(t, e, c, svc))
		require.Equal(t, existing(false), c.release)
	})
}

// Test_Release_FailedUpgradeWithAppliedHash checks a release which is failed while the status has the hash of the requested
// chart and values, as the status of an older operator has it after a failed upgrade, and the one of a failed release which
// was taken over. The upgrade which fails again is rolled back to the deployed revision, which must not be reported as the
// requested one.
func Test_Release_FailedUpgradeWithAppliedHash(t *testing.T) {
	c := &helmInstalls{}
	e := newServiceEnv(t, c)
	e.update(t, `{"database":"a"}`)

	require.True(t, e.reconcile(t).Status.Conditions.IsTrue(platformApi.InstalledCondition))

	// The upgrade to the new values failed
	e.update(t, `{"database":"b"}`)

	objects := e.h.client.PlatformV1().ArangoPlatformServices("test")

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
