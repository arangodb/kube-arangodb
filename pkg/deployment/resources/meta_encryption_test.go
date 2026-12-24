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

package resources

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	pbImplMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1"
	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	schedulerApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1"
	schedulerContainerApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1/container"
	schedulerContainerResourcesApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1/container/resources"
	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
	"github.com/arangodb/kube-arangodb/pkg/deployment/acs"
	"github.com/arangodb/kube-arangodb/pkg/deployment/acs/sutil"
	"github.com/arangodb/kube-arangodb/pkg/deployment/features"
	"github.com/arangodb/kube-arangodb/pkg/deployment/reconciler"
	"github.com/arangodb/kube-arangodb/pkg/deployment/resources/inspector"
	integrationsSidecar "github.com/arangodb/kube-arangodb/pkg/integrations/sidecar"
	"github.com/arangodb/kube-arangodb/pkg/util"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil"
	inspectorInterface "github.com/arangodb/kube-arangodb/pkg/util/k8sutil/inspector"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/inspector/throttle"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/kerrors"
	"github.com/arangodb/kube-arangodb/pkg/util/kclient"
)

const (
	metaTestImage  = "operator:new"
	metaTestSecret = "db-meta-encryption"
)

// metaTestContext implements what the meta encryption needs, everything else panics.
type metaTestContext struct {
	Context

	depl *api.ArangoDeployment
	acs  sutil.ACS
}

func (c *metaTestContext) GetAPIObject() k8sutil.APIObject { return c.depl }
func (c *metaTestContext) GetName() string                 { return c.depl.GetName() }
func (c *metaTestContext) GetStatus() api.DeploymentStatus { return *c.depl.Status.DeepCopy() }
func (c *metaTestContext) GetOperatorImage() string        { return metaTestImage }
func (c *metaTestContext) ACS() sutil.ACS                  { return c.acs }
func (c *metaTestContext) WithStatusUpdate(_ context.Context, f reconciler.DeploymentStatusUpdateFunc) error {
	f(&c.depl.Status)
	return nil
}

// metaTestStore keeps the key id per object, empty for the old format.
type metaTestStore struct {
	objects   map[string]string
	compacted int
}

func (s *metaTestStore) KeyIDs(context.Context) (map[string]int, error) {
	ids := map[string]int{}
	for _, id := range s.objects {
		ids[id]++
	}
	return ids, nil
}

func (s *metaTestStore) Reseal(_ context.Context, keys pbImplMetaV1.SealKeys) (int, error) {
	var n int
	var failed error
	for k, id := range s.objects {
		if id == keys.Active {
			continue
		}
		if _, ok := keys.Keys[id]; id != "" && !ok {
			failed = errors.Errorf("Platform key %q is not available", id)
			continue
		}
		s.objects[k] = keys.Active
		n++
	}
	return n, failed
}

func (s *metaTestStore) Compact(context.Context) error {
	s.compacted++
	return nil
}

type metaTest struct {
	*testing.T

	client kclient.Client
	ctx    *metaTestContext
	r      *Resources
	store  *metaTestStore
}

func newMetaTest(t *testing.T, objects ...string) *metaTest {
	client := kclient.NewFakeClient()
	i := inspector.NewInspector(throttle.NewAlwaysThrottleComponents(), client, "ns", "db")
	m := &metaTest{
		T:      t,
		client: client,
		ctx: &metaTestContext{
			depl: &api.ArangoDeployment{ObjectMeta: meta.ObjectMeta{Name: "db", Namespace: "ns"}},
			acs:  acs.NewACS("", i),
		},
		store: &metaTestStore{objects: map[string]string{}},
	}
	for _, o := range objects {
		m.store.objects[o] = ""
	}
	m.ctx.depl.Status.Conditions.Update(api.ConditionTypeBootstrapCompleted, true, "", "")
	m.r = NewResources("ns", "db", m.ctx)
	m.r.metaEncryption.store = func(context.Context) (metaStore, error) { return m.store, nil }

	feature(t, features.MetaEncryption(), true)
	m.profiles(metaTestImage, true)

	return m
}

func feature(t *testing.T, f features.Feature, enabled bool) {
	before := *f.EnabledPointer()
	*f.EnabledPointer() = enabled
	t.Cleanup(func() { *f.EnabledPointer() = before })
}

func (m *metaTest) cache() inspectorInterface.Inspector {
	require.NoError(m, m.ctx.acs.CurrentClusterCache().Refresh(m.Context()))
	return m.ctx.acs.CurrentClusterCache()
}

// inspect runs both steps the way EnsureCoreResources does, until nothing changes anymore.
func (m *metaTest) inspect() api.Condition {
	for i := 0; i < 10; i++ {
		m.r.metaEncryption.next = time.Time{}
		cachedStatus := m.cache()

		var err error
		if features.MetaEncryption().Enabled() {
			err = m.r.ensureMetaEncryptionSecret(m.Context(), cachedStatus, cachedStatus.SecretsModInterface().V1())
		}
		if err == nil {
			err = m.r.EnsureMetaEncryption(m.Context(), cachedStatus)
		}
		if errors.IsReconcile(err) {
			continue
		}
		require.NoError(m, err)

		c, _ := m.ctx.depl.Status.Conditions.Get(api.ConditionTypeMetaEncrypted)
		return c
	}

	require.Fail(m, "not stable")
	return api.Condition{}
}

func (m *metaTest) requireCondition(status core.ConditionStatus, reason, message string) {
	m.Helper()
	c := m.inspect()
	require.Equal(m, []string{string(status), reason, message}, []string{string(c.Status), c.Reason, c.Message})
}

// propagate lets the time pass that the kubelet needs to update a mounted Secret.
func (m *metaTest) propagate() {
	m.r.metaEncryption.switched = time.Now().Add(-metaEncryptionPropagation)
}

func (m *metaTest) secret() *core.Secret {
	s, err := m.client.Kubernetes().CoreV1().Secrets("ns").Get(m.Context(), metaTestSecret, meta.GetOptions{})
	require.NoError(m, err)
	return s
}

func (m *metaTest) keys() pbImplMetaV1.SealKeys { return pbImplMetaV1.NewSealKeys(m.secret().Data) }

func (m *metaTest) pod(p *core.Pod) {
	_, err := m.client.Kubernetes().CoreV1().Pods("ns").Create(m.Context(), p, meta.CreateOptions{})
	require.NoError(m, err)
}

func (m *metaTest) deletePod(name string) {
	require.NoError(m, m.client.Kubernetes().CoreV1().Pods("ns").Delete(m.Context(), name, meta.DeleteOptions{}))
}

func (m *metaTest) profiles(image string, mount bool) {
	c := m.client.Arango().SchedulerV1().ArangoProfiles("ns")
	var mounts *schedulerContainerResourcesApi.VolumeMounts
	if mount {
		mounts = &schedulerContainerResourcesApi.VolumeMounts{VolumeMounts: []core.VolumeMount{{Name: shared.MetaKeysVolumeName}}}
	}

	for name, sidecar := range map[string]schedulerContainerApi.Container{
		"db-int":         {Image: &schedulerContainerResourcesApi.Image{Image: util.NewType(image)}},
		"db-int-meta-v1": {VolumeMounts: mounts},
	} {
		_ = c.Delete(m.Context(), name, meta.DeleteOptions{})
		_, err := c.Create(m.Context(), &schedulerApi.ArangoProfile{
			ObjectMeta: meta.ObjectMeta{Name: name, Namespace: "ns"},
			Status: schedulerApi.ProfileStatus{Accepted: &schedulerApi.ProfileAcceptedTemplate{Template: &schedulerApi.ProfileTemplate{
				Container: &schedulerApi.ProfileContainerTemplate{Containers: schedulerContainerApi.Containers{shared.IntegrationContainerName: sidecar}},
			}}},
		}, meta.CreateOptions{})
		require.NoError(m, err)
	}
}

// metaPod is a service pod after the webhook injected the profiles.
func metaPod(name, image string, mount bool, mods ...func(*core.Pod)) *core.Pod {
	c := core.Container{Name: shared.IntegrationContainerName, Image: image, Env: []core.EnvVar{{Name: "INTEGRATION_META_V1", Value: "true"}}}
	p := &core.Pod{
		ObjectMeta: meta.ObjectMeta{Name: name, Namespace: "ns", Labels: map[string]string{utilConstants.ProfilesDeployment: "db"}},
		Status:     core.PodStatus{Phase: core.PodRunning},
	}
	if mount {
		v, vm := integrationsSidecar.MetaKeysVolume(metaTestSecret)
		p.Spec.Volumes = append(p.Spec.Volumes, v)
		c.VolumeMounts = append(c.VolumeMounts, vm)
	}
	p.Spec.Containers = []core.Container{{Name: "service"}, c}
	for _, mod := range mods {
		mod(p)
	}
	return p
}

func Test_MetaEncryption_PodsWithoutKey(t *testing.T) {
	phase := func(v core.PodPhase) func(*core.Pod) { return func(p *core.Pod) { p.Status.Phase = v } }
	label := func(k, v string) func(*core.Pod) { return func(p *core.Pod) { p.Labels = map[string]string{k: v} } }
	native := func(p *core.Pod) {
		p.Spec.InitContainers, p.Spec.Containers = p.Spec.Containers[1:], p.Spec.Containers[:1]
	}
	central := func(p *core.Pod) {
		p.Labels = map[string]string{k8sutil.LabelKeyArangoDeployment: "db"}
		p.Spec.Containers[1].Env = nil
		p.Spec.Containers[1].Command = []string{"/usr/bin/arangodb_operator", "sidecar", "--central=true"}
	}
	otherSecret := func(p *core.Pod) { p.Spec.Volumes[0].Secret.SecretName = "db2-meta-encryption" }
	noMeta := func(p *core.Pod) { p.Spec.Containers[1].Env = nil }
	metaOff := func(p *core.Pod) { p.Spec.Containers[1].Env[0].Value = "false" }

	for name, c := range map[string]struct {
		pod          *core.Pod
		open, closed bool // blocks with the image given, blocks without
	}{
		"new pod":                       {metaPod("p", metaTestImage, true), false, false},
		"old pod":                       {metaPod("p", "operator:old", false), true, true},
		"mount but released sidecar":    {metaPod("p", "operator:old", true), true, false},
		"new sidecar without mount":     {metaPod("p", metaTestImage, false), true, true},
		"mount of another Secret":       {metaPod("p", metaTestImage, true, otherSecret), true, true},
		"old native sidecar":            {metaPod("p", "operator:old", false, native), true, true},
		"new native sidecar":            {metaPod("p", metaTestImage, true, native), false, false},
		"old central sidecar":           {metaPod("p", "operator:old", false, central), true, true},
		"new central sidecar":           {metaPod("p", metaTestImage, true, central), false, false},
		"pending old pod":               {metaPod("p", "operator:old", false, phase(core.PodPending)), true, true},
		"finished old pod":              {metaPod("p", "operator:old", false, phase(core.PodSucceeded)), false, false},
		"failed old pod":                {metaPod("p", "operator:old", false, phase(core.PodFailed)), false, false},
		"old pod of another deployment": {metaPod("p", "operator:old", false, label(utilConstants.ProfilesDeployment, "db2")), false, false},
		"old member of another one":     {metaPod("p", "operator:old", false, central, label(k8sutil.LabelKeyArangoDeployment, "db2")), false, false},
		"old pod without any label":     {metaPod("p", "operator:old", false, label("a", "b")), true, true},
		"old sidecar without Meta V1":   {metaPod("p", "operator:old", false, noMeta), false, false},
		"old sidecar, Meta V1 off":      {metaPod("p", "operator:old", false, metaOff), false, false},
	} {
		t.Run(name, func(t *testing.T) {
			expect := func(blocks bool) []string {
				if blocks {
					return []string{"p"}
				}
				return nil
			}
			require.Equal(t, expect(c.open), metaPodsWithoutKey([]*core.Pod{c.pod}, "db", metaTestSecret, metaTestImage))
			require.Equal(t, expect(c.closed), metaPodsWithoutKey([]*core.Pod{c.pod}, "db", metaTestSecret, ""))
		})
	}
}

func Test_MetaEncryption_Secret(t *testing.T) {
	m := newMetaTest(t)
	m.pod(metaPod("old", "operator:old", false))
	m.inspect()

	s := m.secret()
	require.Empty(t, s.GetOwnerReferences())
	require.Len(t, s.Data, 2)
	require.Equal(t, []byte{}, s.Data[pbImplMetaV1.SealActive], "not switched on yet")
	for id, key := range m.keys().Keys {
		require.Len(t, id, 16)
		require.Len(t, key, 32)
	}

	m.inspect()
	require.Equal(t, s.Data, m.secret().Data)

	other := newMetaTest(t)
	other.pod(metaPod("old", "operator:old", false))
	other.inspect()
	require.NotEqual(t, s.Data, other.secret().Data)
}

func Test_MetaEncryption_Secret_BeforeBootstrap(t *testing.T) {
	m := newMetaTest(t)
	m.ctx.depl.Status.Conditions.Remove(api.ConditionTypeBootstrapCompleted)
	m.r.metaEncryption.store = func(context.Context) (metaStore, error) { return nil, errors.Errorf("ArangoDB is not reachable") }

	m.inspect()
	require.Len(t, m.keys().Keys, 1)
	require.Empty(t, m.keys().Active, "nothing is reported or opened without the database")
}

func Test_MetaEncryption_Secret_DatabaseDown(t *testing.T) {
	m := newMetaTest(t)
	m.r.metaEncryption.store = func(context.Context) (metaStore, error) { return nil, errors.Errorf("ArangoDB is not reachable") }

	cachedStatus := m.cache()
	require.EqualError(t, m.r.ensureMetaEncryptionSecret(t.Context(), cachedStatus, cachedStatus.SecretsModInterface().V1()), "ArangoDB is not reachable")

	_, err := m.client.Kubernetes().CoreV1().Secrets("ns").Get(t.Context(), metaTestSecret, meta.GetOptions{})
	require.True(t, kerrors.IsNotFound(err), "a running deployment gets no new key while the old one may be in use")
}

func Test_MetaEncryption_Flow(t *testing.T) {
	m := newMetaTest(t, "a", "b")
	m.pod(metaPod("importer-1", "operator:old", false))
	m.pod(metaPod("autograph-1", "operator:old", false))
	m.pod(metaPod("reasoner-1", metaTestImage, true))

	m.requireCondition(core.ConditionFalse, "Waiting For Pods", "2 objects are not wrapped. Restart these pods, their sidecar cannot read wrapped objects: autograph-1, importer-1")
	require.Empty(t, m.keys().Active)
	require.Equal(t, map[string]string{"a": "", "b": ""}, m.store.objects)

	m.deletePod("autograph-1")
	m.requireCondition(core.ConditionFalse, "Waiting For Pods", "2 objects are not wrapped. Restart these pods, their sidecar cannot read wrapped objects: importer-1")

	m.deletePod("importer-1")
	m.pod(metaPod("importer-2", metaTestImage, true))
	m.requireCondition(core.ConditionFalse, "Enabling", "2 objects are wrapped. Waiting until all sidecars wrap new ones")
	id := m.keys().Active
	require.Len(t, id, 16)
	require.Equal(t, map[string]string{"a": id, "b": id}, m.store.objects)
	require.Equal(t, 1, m.store.compacted)

	t.Run("sidecar that did not see the switch yet", func(t *testing.T) {
		m.store.objects["b"] = ""
		m.requireCondition(core.ConditionFalse, "Enabling", "2 objects are wrapped. Waiting until all sidecars wrap new ones")
		require.Equal(t, id, m.store.objects["b"])

		m.propagate()
		m.requireCondition(core.ConditionTrue, "Wrapped", "2 objects are wrapped")
		require.Equal(t, 3, m.store.compacted, "once more before the condition becomes true")
	})

	t.Run("restored backup", func(t *testing.T) {
		m.store.objects["b"], m.store.objects["c"] = "", ""
		m.requireCondition(core.ConditionTrue, "Wrapped", "3 objects are wrapped")
		require.Equal(t, map[string]string{"a": id, "b": id, "c": id}, m.store.objects)
		require.Equal(t, 4, m.store.compacted)
	})

	t.Run("steady, also after a restart of the Operator", func(t *testing.T) {
		m.r.metaEncryption.switched = time.Time{}
		m.requireCondition(core.ConditionTrue, "Wrapped", "3 objects are wrapped")
		require.Equal(t, 4, m.store.compacted)
		m.propagate()
	})

	t.Run("old pod after the switch", func(t *testing.T) {
		m.pod(metaPod("late", "operator:old", false))
		m.requireCondition(core.ConditionTrue, "Wrapped", "3 objects are wrapped. Restart these pods, their sidecar cannot read them: late")
		require.Equal(t, id, m.keys().Active)
		m.deletePod("late")
	})

	t.Run("next Operator version", func(t *testing.T) {
		// The pods still run the sidecar of the previous version, which can read wrapped objects.
		m.deletePod("importer-2")
		m.pod(metaPod("importer-3", "operator:previous", true))
		m.requireCondition(core.ConditionTrue, "Wrapped", "3 objects are wrapped")
	})

	t.Run("restored backup with a foreign key", func(t *testing.T) {
		m.store.objects["x"], m.store.objects["y"] = "0123456789abcdef", ""
		m.requireCondition(core.ConditionFalse, "Objects Left", "0 objects are not wrapped, 1 objects need a key that Secret db-meta-encryption does not have")
		require.Equal(t, id, m.store.objects["y"], "the other objects are wrapped anyway")
		delete(m.store.objects, "x")
		m.requireCondition(core.ConditionTrue, "Wrapped", "4 objects are wrapped")
	})

	t.Run("deleted Secret", func(t *testing.T) {
		before := m.secret()
		require.NoError(t, m.client.Kubernetes().CoreV1().Secrets("ns").Delete(t.Context(), metaTestSecret, meta.DeleteOptions{}))
		m.requireCondition(core.ConditionFalse, "Key Missing", "Secret db-meta-encryption is missing and 4 objects need it. Restore the Secret, a new key cannot read them")
		_, err := m.client.Kubernetes().CoreV1().Secrets("ns").Get(t.Context(), metaTestSecret, meta.GetOptions{})
		require.True(t, kerrors.IsNotFound(err))

		_, err = m.client.Kubernetes().CoreV1().Secrets("ns").Create(t.Context(), &core.Secret{ObjectMeta: meta.ObjectMeta{Name: metaTestSecret}, Data: before.Data}, meta.CreateOptions{})
		require.NoError(t, err)
		m.requireCondition(core.ConditionTrue, "Wrapped", "4 objects are wrapped")
	})

	t.Run("switched off", func(t *testing.T) {
		*features.MetaEncryption().EnabledPointer() = false
		m.requireCondition(core.ConditionFalse, "Disabling", "Waiting until no sidecar wraps objects anymore")
		require.Equal(t, []byte{}, m.secret().Data[pbImplMetaV1.SealActive], "the entry stays, without it the sidecars refuse to write")
		require.Contains(t, m.secret().Data, id, "backups still need the key")
		require.Equal(t, map[string]string{"a": "", "b": "", "c": "", "y": ""}, m.store.objects)
		require.Equal(t, metaTestSecret, metaKeysSecret("db", m.ctx.GetStatus(), m.cache()), "the mount stays")

		// A sidecar that did not see the change yet
		m.store.objects["c"] = id
		m.requireCondition(core.ConditionFalse, "Disabling", "Waiting until no sidecar wraps objects anymore")
		require.Empty(t, m.store.objects["c"])

		m.propagate()
		m.requireCondition(core.ConditionFalse, "Disabled", "No object is wrapped")
	})

	t.Run("switched on again", func(t *testing.T) {
		*features.MetaEncryption().EnabledPointer() = true
		m.deletePod("importer-3")
		m.requireCondition(core.ConditionFalse, "Enabling", "4 objects are wrapped. Waiting until all sidecars wrap new ones")
		m.propagate()
		m.requireCondition(core.ConditionTrue, "Wrapped", "4 objects are wrapped")
		require.Equal(t, id, m.keys().Active)
	})
}

func Test_MetaEncryption_SecretOfTheCustomer(t *testing.T) {
	key := make([]byte, 32)
	for name, enabled := range map[string]bool{"on": true, "off": false} {
		t.Run(name, func(t *testing.T) {
			m := newMetaTest(t, "a")
			*features.MetaEncryption().EnabledPointer() = enabled
			_, err := m.client.Kubernetes().CoreV1().Secrets("ns").Create(t.Context(), &core.Secret{ObjectMeta: meta.ObjectMeta{Name: metaTestSecret}, Data: map[string][]byte{"mine": key}}, meta.CreateOptions{})
			require.NoError(t, err)

			m.pod(metaPod("old", "operator:old", false))
			m.inspect()
			require.Equal(t, map[string][]byte{"mine": key, pbImplMetaV1.SealActive: {}}, m.secret().Data)

			m.deletePod("old")
			m.inspect()
			require.Equal(t, util.BoolSwitch(enabled, "mine", ""), m.keys().Active)
		})
	}
}

func Test_MetaEncryption_OffFromTheStart(t *testing.T) {
	m := newMetaTest(t, "a")
	*features.MetaEncryption().EnabledPointer() = false

	require.Equal(t, api.Condition{}, m.inspect())
	require.Empty(t, metaKeysSecret("db", m.ctx.GetStatus(), m.cache()))
	require.Equal(t, map[string]string{"a": ""}, m.store.objects)
}

func Test_MetaEncryption_Profiles(t *testing.T) {
	for name, c := range map[string]struct {
		image string
		mount bool
	}{
		"mount accepted, image not yet": {"operator:old", true},
		"image accepted, mount not yet": {metaTestImage, false},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMetaTest(t)
			m.profiles(c.image, c.mount)
			m.requireCondition(core.ConditionFalse, "Waiting For Profiles", "New pods do not get the key yet")
			require.Empty(t, m.keys().Active)

			m.profiles(metaTestImage, true)
			m.requireCondition(core.ConditionFalse, "Enabling", "0 objects are wrapped. Waiting until all sidecars wrap new ones")
			require.NotEmpty(t, m.keys().Active)
		})
	}
}

func Test_MetaEncryption_InvalidKey(t *testing.T) {
	m := newMetaTest(t, "a")
	_, err := m.client.Kubernetes().CoreV1().Secrets("ns").Create(t.Context(), &core.Secret{ObjectMeta: meta.ObjectMeta{Name: metaTestSecret}, Data: map[string][]byte{"mine": []byte("short")}}, meta.CreateOptions{})
	require.NoError(t, err)

	m.requireCondition(core.ConditionFalse, "Key Invalid", `Secret db-meta-encryption: Platform key "mine" has 5 bytes, expected 32`)
	require.Empty(t, m.keys().Active)
	require.Equal(t, map[string]string{"a": ""}, m.store.objects)
}

func Test_MetaEncryption_CentralVolume(t *testing.T) {
	m := newMetaTest(t, "a")
	member := &MemberArangoDPod{context: m.ctx}
	volume := func() *core.Volume {
		m.cache()
		v, _ := member.metaKeysVolume()
		return v
	}

	m.inspect()
	require.Nil(t, volume(), "without central services the member does not serve Meta V1")

	for _, f := range []features.Feature{features.CentralServices(), features.GatewayIntegration(), features.JWTRotation(), features.JWTAsymmetricKey(), features.Gateway()} {
		feature(t, f, true)
	}
	require.Equal(t, &core.Volume{Name: "meta-encryption", VolumeSource: core.VolumeSource{Secret: &core.SecretVolumeSource{SecretName: metaTestSecret}}}, volume())

	require.NoError(t, m.client.Kubernetes().CoreV1().Secrets("ns").Delete(t.Context(), metaTestSecret, meta.DeleteOptions{}))
	require.Equal(t, &core.Volume{Name: "meta-encryption", VolumeSource: core.VolumeSource{Secret: &core.SecretVolumeSource{SecretName: metaTestSecret, Optional: util.NewType(true)}}}, volume())
}

func Test_MetaEncryption_JoinPods(t *testing.T) {
	names := make([]string, 12)
	for i := range names {
		names[i] = fmt.Sprintf("p%02d", i)
	}
	require.Equal(t, "p00, p01, p02, p03, p04, p05, p06, p07, p08, p09 and 2 more", joinMetaPods(names))
	require.Equal(t, "p00, p01", joinMetaPods(names[:2]))
}
