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
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	clientTesting "k8s.io/client-go/testing"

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

	waiting = ". Waiting until all sidecars have the current Secret"
	year    = 365 * 24 * time.Hour
)

// metaTestContext implements what the meta encryption needs, everything else panics.
type metaTestContext struct {
	Context

	depl    *api.ArangoDeployment
	acs     sutil.ACS
	updates int
	down    bool // the condition cannot be written
}

func (c *metaTestContext) GetAPIObject() k8sutil.APIObject { return c.depl }
func (c *metaTestContext) GetName() string                 { return c.depl.GetName() }
func (c *metaTestContext) GetStatus() api.DeploymentStatus { return *c.depl.Status.DeepCopy() }
func (c *metaTestContext) GetOperatorImage() string        { return metaTestImage }
func (c *metaTestContext) ACS() sutil.ACS                  { return c.acs }
func (c *metaTestContext) WithStatusUpdate(_ context.Context, f reconciler.DeploymentStatusUpdateFunc) error {
	if c.down {
		return errMetaTestDown
	}
	if f(&c.depl.Status) {
		c.updates++
	}
	return nil
}

var errMetaTestDown = errors.Errorf("connection refused")

// metaTestStore keeps the key id per object, empty for the old format.
type metaTestStore struct {
	objects   map[string]string
	damaged   string // the object that cannot be opened
	down      string // the call that fails
	tried     int    // objects in the last rewrite
	compacted int
}

// call fails like the database does. Without a time limit it could stop the whole reconciliation.
func (s *metaTestStore) call(ctx context.Context, name string) error {
	if _, limited := ctx.Deadline(); !limited {
		return errors.Errorf("%s has no time limit", name)
	}
	if s.down == name {
		return errMetaTestDown
	}
	return nil
}

func (s *metaTestStore) KeyIDs(ctx context.Context) (map[string][]string, error) {
	if err := s.call(ctx, "KeyIDs"); err != nil {
		return nil, err
	}

	ids := map[string][]string{}
	for k, id := range s.objects {
		ids[id] = append(ids[id], k)
	}
	return ids, nil
}

func (s *metaTestStore) Reseal(ctx context.Context, keys pbImplMetaV1.SealKeys, documents []string) (int, error) {
	if err := s.call(ctx, "Reseal"); err != nil {
		return 0, err
	}

	s.tried = len(documents)

	var n int
	var failed error
	for _, k := range documents {
		if k == s.damaged {
			failed = errors.Errorf("message authentication failed")
			continue
		}
		if _, ok := keys.Keys[s.objects[k]]; s.objects[k] != "" && !ok {
			failed = errors.Errorf("Platform key %q is not available", s.objects[k])
			continue
		}
		s.objects[k] = keys.Active
		n++
	}
	return n, failed
}

func (s *metaTestStore) Compact(ctx context.Context) error {
	if err := s.call(ctx, "Compact"); err != nil {
		return err
	}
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
	var hash string
	if reason == "Wrapped" {
		hash = m.keys().Active
	}
	require.Equal(m, []string{string(status), reason, message, hash}, []string{string(c.Status), c.Reason, c.Message, c.Hash})

	switch reason {
	case "Wrapped", "Disabled", "Key Missing", "Key Invalid":
		m.requirePause(time.Minute)
	case "Objects Left":
	default:
		m.requirePause(10 * time.Second)
	}
}

func (m *metaTest) requirePause(d time.Duration) {
	m.Helper()
	require.WithinDuration(m, time.Now().Add(d), m.r.metaEncryption.next, time.Second)
}

// requireDown runs the step while this call to the database fails.
func (m *metaTest) requireDown(call string) {
	m.Helper()
	before, _ := m.ctx.depl.Status.Conditions.Get(api.ConditionTypeMetaEncrypted)
	m.store.down, m.r.metaEncryption.next = call, time.Time{}
	require.Equal(m, errMetaTestDown, m.r.EnsureMetaEncryption(m.Context(), m.cache()))
	m.requirePause(10 * time.Second)
	m.store.down = ""
	after, _ := m.ctx.depl.Status.Conditions.Get(api.ConditionTypeMetaEncrypted)
	require.Equal(m, before, after)
}

// wrapped sets the condition of a deployment that is done with this key.
func (m *metaTest) wrapped(key string) {
	m.ctx.depl.Status.Conditions.UpdateWithHash(api.ConditionTypeMetaEncrypted, true, "Wrapped", "", key)
}

// propagate lets the time pass that the kubelet needs to update a mounted Secret.
func (m *metaTest) propagate() {
	m.r.metaEncryption.changed = time.Now().Add(-3 * time.Minute)
}

// restart forgets what the Operator keeps in memory.
func (m *metaTest) restart() {
	m.r.metaEncryption.secret, m.r.metaEncryption.changed = nil, time.Time{}
}

func (m *metaTest) secret() *core.Secret {
	s, err := m.client.Kubernetes().CoreV1().Secrets("ns").Get(m.Context(), metaTestSecret, meta.GetOptions{})
	require.NoError(m, err)
	return s
}

func (m *metaTest) keys() pbImplMetaV1.SealKeys { return pbImplMetaV1.NewSealKeys(m.secret().Data) }

func (m *metaTest) newest() string {
	id, err := m.keys().Newest()
	require.NoError(m, err)
	return id
}

func (m *metaTest) createSecret(data map[string][]byte, owner ...meta.OwnerReference) {
	_, err := m.client.Kubernetes().CoreV1().Secrets("ns").Create(m.Context(), &core.Secret{ObjectMeta: meta.ObjectMeta{Name: metaTestSecret, OwnerReferences: owner}, Data: data}, meta.CreateOptions{})
	require.NoError(m, err)
}

func (m *metaTest) updateSecret(mod func(data map[string][]byte)) {
	s := m.secret()
	mod(s.Data)
	_, err := m.client.Kubernetes().CoreV1().Secrets("ns").Update(m.Context(), s, meta.UpdateOptions{})
	require.NoError(m, err)
}

func (m *metaTest) deleteSecret() *core.Secret {
	s := m.secret()
	require.NoError(m, m.client.Kubernetes().CoreV1().Secrets("ns").Delete(m.Context(), metaTestSecret, meta.DeleteOptions{}))
	return s
}

func (m *metaTest) pod(p *core.Pod) {
	_, err := m.client.Kubernetes().CoreV1().Pods("ns").Create(m.Context(), p, meta.CreateOptions{})
	require.NoError(m, err)
}

func (m *metaTest) deletePod(name string) {
	require.NoError(m, m.client.Kubernetes().CoreV1().Pods("ns").Delete(m.Context(), name, meta.DeleteOptions{}))
}

func (m *metaTest) profiles(image string, mount bool) {
	c := m.client.Arango().SchedulerV1().ArangoProfiles("ns")
	mounts := &schedulerContainerResourcesApi.VolumeMounts{VolumeMounts: []core.VolumeMount{{Name: util.BoolSwitch(mount, shared.MetaKeysVolumeName, "other")}}}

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
	otherVolume := func(p *core.Pod) { p.Spec.Containers[1].VolumeMounts[0].Name = "other" }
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
		"mount of another volume":       {metaPod("p", metaTestImage, true, otherVolume), true, true},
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

	pods := []*core.Pod{metaPod("b", "operator:old", false), metaPod("a", "operator:old", false)}
	require.Equal(t, []string{"a", "b"}, metaPodsWithoutKey(pods, "db", metaTestSecret, ""), "the message does not depend on the order in the cache")
}

func Test_MetaEncryption_Secret(t *testing.T) {
	m := newMetaTest(t)
	m.pod(metaPod("old", "operator:old", false))
	m.inspect()

	s := m.secret()
	id := m.newest()
	require.Empty(t, s.GetOwnerReferences())
	require.Equal(t, map[string][]byte{id: s.Data[id], pbImplMetaV1.SealActive: {}}, s.Data, "not switched on yet")
	require.Len(t, s.Data[id], 32)
	require.Regexp(t, `^\d{8}T\d{6}Z-[0-9a-f]{16}$`, id)
	created, err := time.Parse("20060102T150405Z", id[:16])
	require.NoError(t, err)
	require.WithinDuration(t, time.Now(), created, time.Minute)

	m.inspect()
	require.Equal(t, s.Data, m.secret().Data)

	other := newMetaTest(t)
	other.inspect()
	require.NotEqual(t, id[16:], other.newest()[16:], "two deployments can be created in the same second")
	require.NotEqual(t, s.Data[id], other.secret().Data[other.newest()])
}

func Test_MetaEncryption_Secret_OldCache(t *testing.T) {
	m := newMetaTest(t)
	cachedStatus := m.cache()
	m.createSecret(map[string][]byte{"mine": make([]byte, 32)})

	require.True(t, errors.IsReconcile(m.r.ensureMetaEncryptionSecret(t.Context(), cachedStatus, cachedStatus.SecretsModInterface().V1())))
	require.Equal(t, map[string][]byte{"mine": make([]byte, 32)}, m.secret().Data)
}

func Test_MetaEncryption_Secret_EmptyInOldCache(t *testing.T) {
	m := newMetaTest(t)
	_, err := m.client.Kubernetes().CoreV1().Secrets("ns").Create(t.Context(), &core.Secret{ObjectMeta: meta.ObjectMeta{Name: metaTestSecret, ResourceVersion: "7"}}, meta.CreateOptions{})
	require.NoError(t, err)

	var sent string
	m.client.Kubernetes().(*fake.Clientset).PrependReactor("patch", "secrets", func(a clientTesting.Action) (bool, runtime.Object, error) {
		sent = string(a.(clientTesting.PatchAction).GetPatch())
		return false, nil, nil
	})
	require.True(t, errors.IsReconcile(m.r.EnsureMetaEncryption(t.Context(), m.cache())))
	require.Equal(t, `[{"op":"add","path":"/metadata/resourceVersion","value":"7"},{"op":"add","path":"/data","value":{"active":""}}]`, sent)
}

func Test_MetaEncryption_Secret_NotInCacheYet(t *testing.T) {
	m := newMetaTest(t, "a")
	m.pod(metaPod("old", "operator:old", false))
	require.NoError(t, m.r.EnsureMetaEncryption(t.Context(), m.cache()))
	m.requirePause(10 * time.Second)
	_, known := m.ctx.depl.Status.Conditions.Get(api.ConditionTypeMetaEncrypted)
	require.False(t, known)

	// The active entry of the customer is still checked
	m.createSecret(map[string][]byte{"mine": make([]byte, 32), pbImplMetaV1.SealActive: []byte("mine")})
	m.requireCondition(core.ConditionFalse, "Waiting For Pods", "1 objects are not wrapped. Restart these pods, their sidecar cannot read wrapped objects: old")
	require.Empty(t, m.keys().Active)
}

func Test_MetaEncryption_Secret_BeforeBootstrap(t *testing.T) {
	m := newMetaTest(t)
	m.ctx.depl.Status.Conditions.Remove(api.ConditionTypeBootstrapCompleted)
	m.r.metaEncryption.store = func(context.Context) (metaStore, error) { return nil, errors.Errorf("ArangoDB is not reachable") }

	require.Equal(t, api.Condition{}, m.inspect(), "nothing is reported without the database")
	require.Len(t, m.keys().Keys, 1)
	require.Empty(t, m.keys().Active)
}

func Test_MetaEncryption_Secret_DatabaseDown(t *testing.T) {
	m := newMetaTest(t)
	for name, store := range map[string]func(context.Context) (metaStore, error){
		"not reachable": func(context.Context) (metaStore, error) { return nil, errMetaTestDown },
		"query fails":   func(context.Context) (metaStore, error) { return &metaTestStore{down: "KeyIDs"}, nil },
	} {
		t.Run(name, func(t *testing.T) {
			m.r.metaEncryption.store = store
			cachedStatus := m.cache()
			require.Equal(t, errMetaTestDown, m.r.ensureMetaEncryptionSecret(t.Context(), cachedStatus, cachedStatus.SecretsModInterface().V1()))

			_, err := m.client.Kubernetes().CoreV1().Secrets("ns").Get(t.Context(), metaTestSecret, meta.GetOptions{})
			require.True(t, kerrors.IsNotFound(err), "a running deployment gets no new key while the old one may be in use")
		})
	}
}

func Test_MetaEncryption_DatabaseHangs(t *testing.T) {
	m := newMetaTest(t)

	var limits []time.Duration
	m.r.metaEncryption.store = func(ctx context.Context) (metaStore, error) {
		deadline, _ := ctx.Deadline()
		limits = append(limits, time.Until(deadline).Round(time.Second))
		return m.store, nil
	}

	m.inspect()
	require.Equal(t, []time.Duration{5 * time.Second, 30 * time.Second}, limits, "before the Secret is created, and for the rest")

	calls := 0
	m.r.metaEncryption.store = func(context.Context) (metaStore, error) { calls++; return nil, context.DeadlineExceeded }
	m.inspect()
	m.requirePause(10 * time.Second)
	require.NoError(t, m.r.EnsureMetaEncryption(t.Context(), m.cache()))
	require.Equal(t, 1, calls, "not again before the pause is over")
}

func Test_MetaEncryption_Flow(t *testing.T) {
	m := newMetaTest(t, "a", "b")
	m.pod(metaPod("service-b-1", "operator:old", true))
	m.pod(metaPod("service-a-1", "operator:old", false))
	m.pod(metaPod("service-c-1", metaTestImage, true))

	m.requireCondition(core.ConditionFalse, "Waiting For Pods", "2 objects are not wrapped. Restart these pods, their sidecar cannot read wrapped objects: service-a-1, service-b-1")
	require.Empty(t, m.keys().Active)
	require.Equal(t, map[string]string{"a": "", "b": ""}, m.store.objects)

	m.deletePod("service-a-1")
	m.requireCondition(core.ConditionFalse, "Waiting For Pods", "2 objects are not wrapped. Restart these pods, their sidecar cannot read wrapped objects: service-b-1")

	m.deletePod("service-b-1")
	m.pod(metaPod("service-b-2", metaTestImage, true))
	id := m.newest()
	m.requireCondition(core.ConditionFalse, "Enabling", "0 of 2 objects are wrapped with key "+id+waiting)
	m.r.metaEncryption.changed = time.Now().Add(-170 * time.Second)
	m.requireCondition(core.ConditionFalse, "Enabling", "0 of 2 objects are wrapped with key "+id+waiting)
	require.Empty(t, m.keys().Active)

	m.propagate()
	m.requireCondition(core.ConditionFalse, "Enabling", "0 of 2 objects are wrapped with key "+id+waiting)
	require.Equal(t, id, m.keys().Active)
	require.Equal(t, map[string]string{"a": "", "b": ""}, m.store.objects, "a sidecar that did not see the change yet still writes the old format")

	m.propagate()
	m.requireCondition(core.ConditionFalse, "Enabling", "0 of 2 objects are wrapped with key "+id)
	require.Equal(t, map[string]string{"a": id, "b": id}, m.store.objects)
	require.Equal(t, 0, m.store.compacted)
	m.requireCondition(core.ConditionTrue, "Wrapped", "2 objects are wrapped with key "+id)
	require.Equal(t, 1, m.store.compacted)

	t.Run("steady, also after a restart of the Operator", func(t *testing.T) {
		m.restart()
		m.requireCondition(core.ConditionTrue, "Wrapped", "2 objects are wrapped with key "+id)
		require.Equal(t, 1, m.store.compacted)
	})

	t.Run("restored backup", func(t *testing.T) {
		m.store.objects["b"], m.store.objects["c"] = "", ""
		m.requireCondition(core.ConditionFalse, "Enabling", "1 of 3 objects are wrapped with key "+id)
		require.Equal(t, map[string]string{"a": id, "b": id, "c": id}, m.store.objects)

		// The Operator stops before the previous versions of the objects are gone
		m.restart()
		m.requireCondition(core.ConditionFalse, "Enabling", "3 of 3 objects are wrapped with key "+id+waiting)
		m.propagate()
		m.requireCondition(core.ConditionTrue, "Wrapped", "3 objects are wrapped with key "+id)
		require.Equal(t, 2, m.store.compacted)
	})

	t.Run("old pod after the switch", func(t *testing.T) {
		m.pod(metaPod("late", "operator:old", false))
		m.requireCondition(core.ConditionTrue, "Wrapped", "3 objects are wrapped with key "+id+". Restart these pods, their sidecar cannot read them: late")
		require.Equal(t, id, m.keys().Active)

		m.store.objects["b"] = ""
		m.requireCondition(core.ConditionFalse, "Waiting For Pods", "1 objects are not wrapped. Restart these pods, their sidecar cannot read wrapped objects: late")
		m.deletePod("late")
		m.requireCondition(core.ConditionFalse, "Enabling", "2 of 3 objects are wrapped with key "+id)
		m.requireCondition(core.ConditionTrue, "Wrapped", "3 objects are wrapped with key "+id)
	})

	t.Run("next Operator version", func(t *testing.T) {
		// The pods still run the sidecar of the previous version, which can read wrapped objects.
		m.deletePod("service-b-2")
		m.pod(metaPod("service-b-3", "operator:previous", true))
		m.requireCondition(core.ConditionTrue, "Wrapped", "3 objects are wrapped with key "+id)
	})

	t.Run("restored backup with a foreign key", func(t *testing.T) {
		m.store.objects["x"], m.store.objects["y"], m.store.objects["z"] = "0123456789abcdef", "", "0123456789abcdef"
		m.requireCondition(core.ConditionFalse, "Objects Left", "3 of 6 objects are wrapped with key "+id+", Secret db-meta-encryption has no key for 2 of them")
		m.requirePause(10 * time.Second)
		require.Equal(t, id, m.store.objects["y"], "the other objects are wrapped anyway")
		m.requireCondition(core.ConditionFalse, "Objects Left", "4 of 6 objects are wrapped with key "+id+", Secret db-meta-encryption has no key for 2 of them")
		m.requirePause(time.Minute)
		require.Equal(t, 1, m.store.tried, "not all of them every minute")
		delete(m.store.objects, "x")
		delete(m.store.objects, "z")
		m.requireCondition(core.ConditionTrue, "Wrapped", "4 objects are wrapped with key "+id)
	})

	t.Run("deleted Secret", func(t *testing.T) {
		before := m.deleteSecret()
		for _, enabled := range []bool{false, true} {
			*features.MetaEncryption().EnabledPointer() = enabled
			m.requireCondition(core.ConditionFalse, "Key Missing", "Secret db-meta-encryption is missing and 4 objects need it. Restore the Secret, a new key cannot read them")
			require.Equal(t, metaTestSecret, metaKeysSecret("db", m.ctx.GetStatus(), m.cache()), "running pods still have the keys")
		}
		_, err := m.client.Kubernetes().CoreV1().Secrets("ns").Get(t.Context(), metaTestSecret, meta.GetOptions{})
		require.True(t, kerrors.IsNotFound(err))

		m.createSecret(before.Data)
		m.requireCondition(core.ConditionFalse, "Enabling", "4 of 4 objects are wrapped with key "+id+waiting)
		m.propagate()
		m.requireCondition(core.ConditionTrue, "Wrapped", "4 objects are wrapped with key "+id)
	})

	t.Run("switched off", func(t *testing.T) {
		compacted := m.store.compacted
		*features.MetaEncryption().EnabledPointer() = false
		m.restart()
		m.pod(metaPod("late", "operator:old", false))
		for i := 0; i < 2; i++ {
			m.requireCondition(core.ConditionFalse, "Disabling", "0 of 4 objects are in the old format"+waiting)
		}
		require.Equal(t, []byte{}, m.secret().Data[pbImplMetaV1.SealActive], "the entry stays, without it the sidecars refuse to write")
		require.Contains(t, m.secret().Data, id, "backups still need the key")

		m.propagate()
		m.requireCondition(core.ConditionFalse, "Disabling", "0 of 4 objects are in the old format")
		require.Equal(t, map[string]string{"a": "", "b": "", "c": "", "y": ""}, m.store.objects)
		m.requireCondition(core.ConditionFalse, "Disabled", "4 objects are in the old format")
		require.Equal(t, compacted, m.store.compacted)
		require.Equal(t, metaTestSecret, metaKeysSecret("db", m.ctx.GetStatus(), m.cache()), "without the mount the pods would be replaced")
		m.deletePod("late")

		before := m.deleteSecret()
		m.requireCondition(core.ConditionFalse, "Disabled", "4 objects are in the old format")
		require.Empty(t, metaKeysSecret("db", m.ctx.GetStatus(), m.cache()))

		// The customer restores a copy from the time when the key was active
		before.Data[pbImplMetaV1.SealActive] = []byte(id)
		m.createSecret(before.Data)
	})

	t.Run("switched on again", func(t *testing.T) {
		*features.MetaEncryption().EnabledPointer() = true
		m.deletePod("service-b-3")
		m.requireCondition(core.ConditionFalse, "Enabling", "0 of 4 objects are wrapped with key "+id+waiting)
		require.Empty(t, m.keys().Active, "the Secret was gone, the wait starts again")
		m.propagate()
		m.requireCondition(core.ConditionFalse, "Enabling", "0 of 4 objects are wrapped with key "+id+waiting)
		require.Equal(t, id, m.keys().Active)
	})
}

func Test_MetaEncryption_SecretOfTheCustomer(t *testing.T) {
	key := make([]byte, 32)
	for name, c := range map[string]struct {
		data    map[string][]byte
		enabled bool
	}{
		"on":                    {map[string][]byte{"mine": key}, true},
		"on, active filled in":  {map[string][]byte{"mine": key, pbImplMetaV1.SealActive: []byte("mine")}, true},
		"off":                   {map[string][]byte{"mine": key}, false},
		"off, active filled in": {map[string][]byte{"mine": key, pbImplMetaV1.SealActive: []byte("mine")}, false},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMetaTest(t, "a")
			*features.MetaEncryption().EnabledPointer() = c.enabled
			m.createSecret(c.data)

			m.pod(metaPod("old", "operator:old", false))
			m.inspect()
			require.Equal(t, map[string][]byte{"mine": key, pbImplMetaV1.SealActive: {}}, m.secret().Data)
			require.Equal(t, map[string]string{"a": ""}, m.store.objects)

			m.deletePod("old")
			for i := 0; i < 3; i++ {
				m.propagate()
				m.inspect()
			}
			expected := util.BoolSwitch(c.enabled, "mine", "")
			require.Equal(t, map[string][]byte{"mine": key, pbImplMetaV1.SealActive: []byte(expected)}, m.secret().Data)
			require.Equal(t, map[string]string{"a": expected}, m.store.objects)
		})
	}
}

func Test_MetaEncryption_OffFromTheStart(t *testing.T) {
	m := newMetaTest(t, "a")
	*features.MetaEncryption().EnabledPointer() = false
	m.r.metaEncryption.store = func(context.Context) (metaStore, error) {
		require.Fail(t, "the database is not asked")
		return m.store, nil
	}

	require.Equal(t, api.Condition{}, m.inspect())
	require.Empty(t, metaKeysSecret("db", m.ctx.GetStatus(), m.cache()))
	require.Equal(t, map[string]string{"a": ""}, m.store.objects)
}

func Test_MetaEncryption_Profiles(t *testing.T) {
	for name, c := range map[string]struct {
		image string
		mount bool
		ready func(m *metaTest)
	}{
		"mount accepted, image not yet": {"operator:old", true, func(m *metaTest) { m.profiles(metaTestImage, true) }},
		"image accepted, mount not yet": {metaTestImage, false, func(m *metaTest) { m.profiles(metaTestImage, true) }},
		"not used by a central sidecar": {"operator:old", false, func(m *metaTest) {
			m.ctx.depl.Status.Conditions.Update(api.ConditionTypeGatewaySidecarEnabled, true, "", "")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMetaTest(t)
			m.profiles(c.image, c.mount)
			m.requireCondition(core.ConditionFalse, "Waiting For Profiles", "New pods do not get the key yet")
			require.Empty(t, m.keys().Active)

			c.ready(m)
			m.requireCondition(core.ConditionFalse, "Enabling", "0 of 0 objects are wrapped with key "+m.newest()+waiting)
		})
	}
}

func Test_MetaEncryption_Profiles_NotReady(t *testing.T) {
	for _, name := range []string{"db-int", "db-int-meta-v1"} {
		t.Run(name, func(t *testing.T) {
			m := newMetaTest(t)
			c := m.client.Arango().SchedulerV1().ArangoProfiles("ns")

			// Not accepted yet
			_, err := c.Update(t.Context(), &schedulerApi.ArangoProfile{ObjectMeta: meta.ObjectMeta{Name: name, Namespace: "ns"}}, meta.UpdateOptions{})
			require.NoError(t, err)
			m.requireCondition(core.ConditionFalse, "Waiting For Profiles", "New pods do not get the key yet")

			require.NoError(t, c.Delete(t.Context(), name, meta.DeleteOptions{}))
			m.requireCondition(core.ConditionFalse, "Waiting For Profiles", "New pods do not get the key yet")
		})
	}
}

func Test_MetaEncryption_ActiveWrittenBack(t *testing.T) {
	m := newMetaTest(t, "a")
	m.pod(metaPod("old", "operator:old", false))
	m.inspect()

	// A tool fills in the entry before every pod can read wrapped objects
	m.updateSecret(func(data map[string][]byte) { data[pbImplMetaV1.SealActive] = []byte(m.newest()) })
	m.inspect()
	m.propagate()
	m.requireCondition(core.ConditionFalse, "Waiting For Pods", "1 objects are not wrapped. Restart these pods, their sidecar cannot read wrapped objects: old")
	require.Equal(t, map[string]string{"a": ""}, m.store.objects)

	m.deletePod("old")
	m.pod(metaPod("new", "operator:previous", true))
	m.requireCondition(core.ConditionFalse, "Enabling", "0 of 1 objects are wrapped with key "+m.newest())
	require.Equal(t, map[string]string{"a": m.newest()}, m.store.objects)
}

func Test_MetaEncryption_InvalidKey(t *testing.T) {
	const short = `Platform key "mine" has 5 bytes, expected 32`
	for name, c := range map[string]struct {
		data    map[string][]byte
		message string
	}{
		"no active entry":  {map[string][]byte{"mine": []byte("short")}, short},
		"active filled in": {map[string][]byte{"mine": []byte("short"), pbImplMetaV1.SealActive: []byte("mine")}, short},
		"empty Secret":     {nil, `Platform key "" is not available`},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMetaTest(t, "a")
			m.pod(metaPod("old", "operator:old", false))
			m.createSecret(c.data)
			m.requireCondition(core.ConditionFalse, "Key Invalid", "Secret db-meta-encryption: "+c.message)

			m.updateSecret(func(data map[string][]byte) { data["mine"] = make([]byte, 32) })
			m.requireCondition(core.ConditionFalse, "Waiting For Pods", "1 objects are not wrapped. Restart these pods, their sidecar cannot read wrapped objects: old")
			require.Empty(t, m.keys().Active)
		})
	}
}

// metaKeyID is the id the Operator gave to a key that was created at this age.
func metaKeyID(age time.Duration) string {
	return time.Now().Add(-age).UTC().Format("20060102T150405Z") + "-0123456789abcdef"
}

func Test_MetaEncryption_Rotation(t *testing.T) {
	key := make([]byte, 32)

	for name, c := range map[string]struct {
		active string
		added  string // by the customer, otherwise the Operator adds the next key
	}{
		"key of the Operator after a year": {active: metaKeyID(year)},
		"next key of the customer":         {active: "key-1", added: "key-2"},
		"customer takes over":              {active: metaKeyID(time.Hour), added: "mine"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMetaTest(t)
			m.store.objects = map[string]string{"a": c.active, "b": c.active}
			m.wrapped(c.active)
			m.createSecret(map[string][]byte{c.active: key, pbImplMetaV1.SealActive: []byte(c.active)})
			if c.added != "" {
				m.requireCondition(core.ConditionTrue, "Wrapped", "2 objects are wrapped with key "+c.active)
				m.updateSecret(func(data map[string][]byte) { data[c.added] = key })
			}

			m.inspect()
			next := m.newest()
			if c.added != "" {
				require.Equal(t, c.added, next)
			}
			require.Len(t, m.keys().Keys, 2)

			// The sidecars use the next key only after all of them can read it. The wait starts again with the Operator.
			for _, step := range []struct {
				active string
				then   func()
			}{{c.active, m.restart}, {c.active, m.propagate}, {next, m.propagate}} {
				m.requireCondition(core.ConditionTrue, "Rotating", "0 of 2 objects are wrapped with key "+next+waiting)
				require.Equal(t, step.active, m.keys().Active)
				require.Equal(t, map[string]string{"a": c.active, "b": c.active}, m.store.objects)
				step.then()
			}

			// A sidecar that still used the previous key
			m.store.objects["c"] = c.active
			m.requireCondition(core.ConditionTrue, "Rotating", "0 of 3 objects are wrapped with key "+next)
			require.Equal(t, map[string]string{"a": next, "b": next, "c": next}, m.store.objects)
			m.requireCondition(core.ConditionTrue, "Wrapped", "3 objects are wrapped with key "+next)
			require.Equal(t, 1, m.store.compacted)

			// Backups need the previous key
			require.Equal(t, map[string][]byte{c.active: key, next: m.keys().Keys[next], pbImplMetaV1.SealActive: []byte(next)}, m.secret().Data)
			m.store.objects["d"] = c.active
			m.requireCondition(core.ConditionTrue, "Rotating", "3 of 4 objects are wrapped with key "+next)
			m.requireCondition(core.ConditionTrue, "Wrapped", "4 objects are wrapped with key "+next)
			require.Equal(t, next, m.store.objects["d"])
		})
	}
}

func Test_MetaEncryption_NoRotation(t *testing.T) {
	key := make([]byte, 32)

	for name, id := range map[string]string{
		"less than a year": metaKeyID(year - time.Minute),
		"in the future":    metaKeyID(-time.Hour),
		"other name":       "0123456789abcdef",
		"only a year":      "2020-key",
	} {
		t.Run(name, func(t *testing.T) {
			m := newMetaTest(t)
			m.store.objects["a"] = id
			m.wrapped(id)
			m.createSecret(map[string][]byte{id: key, pbImplMetaV1.SealActive: []byte(id)})
			m.inspect()
			m.propagate()
			m.requireCondition(core.ConditionTrue, "Wrapped", "1 objects are wrapped with key "+id)
			require.Equal(t, map[string][]byte{id: key, pbImplMetaV1.SealActive: []byte(id)}, m.secret().Data)
		})
	}

	t.Run("Secret of another controller", func(t *testing.T) {
		m := newMetaTest(t)
		id := metaKeyID(2 * year)
		m.wrapped(id)
		m.createSecret(map[string][]byte{id: key, pbImplMetaV1.SealActive: []byte(id)}, meta.OwnerReference{Kind: "ExternalSecret", Name: "mine"})
		m.requireCondition(core.ConditionTrue, "Wrapped", "0 objects are wrapped with key "+id)
		require.Equal(t, map[string][]byte{id: key, pbImplMetaV1.SealActive: []byte(id)}, m.secret().Data)
	})

	t.Run("switched off", func(t *testing.T) {
		m := newMetaTest(t)
		*features.MetaEncryption().EnabledPointer() = false
		id := metaKeyID(2 * year)
		m.createSecret(map[string][]byte{id: key, pbImplMetaV1.SealActive: {}})
		m.inspect()
		require.Equal(t, map[string][]byte{id: key, pbImplMetaV1.SealActive: {}}, m.secret().Data)
	})
}

func Test_MetaEncryption_Rotation_NoObjects(t *testing.T) {
	m := newMetaTest(t)
	m.wrapped("key-1")
	m.createSecret(map[string][]byte{"key-1": make([]byte, 32), "key-2": make([]byte, 32), pbImplMetaV1.SealActive: []byte("key-1")})

	// A sidecar can still store one with the previous key
	for _, active := range []string{"key-1", "key-2"} {
		m.requireCondition(core.ConditionTrue, "Rotating", "0 of 0 objects are wrapped with key key-2"+waiting)
		require.Equal(t, active, m.keys().Active)
		m.propagate()
	}
	m.requireCondition(core.ConditionTrue, "Wrapped", "0 objects are wrapped with key key-2")
}

func Test_MetaEncryption_Rotation_ActiveByHand(t *testing.T) {
	m := newMetaTest(t)
	m.store.objects["a"] = "key-1"
	m.wrapped("key-1")
	m.createSecret(map[string][]byte{"key-1": make([]byte, 32), "key-2": make([]byte, 32), pbImplMetaV1.SealActive: []byte("key-2")})

	// The sidecars need time to see the change
	m.requireCondition(core.ConditionTrue, "Rotating", "0 of 1 objects are wrapped with key key-2"+waiting)
	require.Equal(t, map[string]string{"a": "key-1"}, m.store.objects)
	m.propagate()
	m.requireDown("KeyIDs")
	m.requireCondition(core.ConditionTrue, "Rotating", "0 of 1 objects are wrapped with key key-2")
	require.Equal(t, map[string]string{"a": "key-2"}, m.store.objects)

	// The previous versions of the objects are not gone yet
	m.requireDown("Compact")
	m.requireCondition(core.ConditionTrue, "Wrapped", "1 objects are wrapped with key key-2")
	require.Equal(t, 1, m.store.compacted)

	// Back to the previous key, the sidecars use it at once
	m.updateSecret(func(data map[string][]byte) { data[pbImplMetaV1.SealActive] = []byte("key-1") })
	m.store.objects["b"] = "key-1"
	for _, active := range []string{"key-1", "key-2"} {
		m.requireCondition(core.ConditionTrue, "Rotating", "1 of 2 objects are wrapped with key key-2"+waiting)
		require.Equal(t, active, m.keys().Active)
		m.propagate()
	}
	require.Equal(t, map[string]string{"a": "key-2", "b": "key-1"}, m.store.objects)
	m.requireCondition(core.ConditionTrue, "Rotating", "1 of 2 objects are wrapped with key key-2")
	require.Equal(t, map[string]string{"a": "key-2", "b": "key-2"}, m.store.objects)
}

func Test_MetaEncryption_Rotation_InvalidKey(t *testing.T) {
	// The sidecars cannot store objects with the second key, so it does not stay active.
	for active, expected := range map[string]string{"key-1": "key-1", "key-2": ""} {
		t.Run(active, func(t *testing.T) {
			m := newMetaTest(t)
			m.store.objects["a"] = "key-1"
			m.wrapped("key-1")
			m.createSecret(map[string][]byte{"key-1": make([]byte, 32), "key-2": []byte("short"), pbImplMetaV1.SealActive: []byte(active)})

			for i := 0; i < 2; i++ {
				m.requireCondition(core.ConditionFalse, "Key Invalid", `Secret db-meta-encryption: Platform key "key-2" has 5 bytes, expected 32`)
				m.propagate()
			}
			require.Equal(t, expected, m.keys().Active)
			require.Equal(t, map[string]string{"a": "key-1"}, m.store.objects)
		})
	}
}

func Test_MetaEncryption_Rotation_KubernetesDown(t *testing.T) {
	m := newMetaTest(t)
	m.store.objects["a"] = "key-1"
	m.wrapped("key-1")
	m.createSecret(map[string][]byte{"key-1": make([]byte, 32), "key-2": make([]byte, 32), pbImplMetaV1.SealActive: []byte("key-1")})
	m.inspect()
	m.propagate()

	secrets := &m.client.Kubernetes().(*fake.Clientset).Fake
	reactors := secrets.ReactionChain
	secrets.PrependReactor("patch", "secrets", func(clientTesting.Action) (bool, runtime.Object, error) { return true, nil, errMetaTestDown })
	m.r.metaEncryption.next = time.Time{}
	require.ErrorIs(t, m.r.EnsureMetaEncryption(t.Context(), m.cache()), errMetaTestDown)
	m.requirePause(10 * time.Second)
	secrets.ReactionChain = reactors
	m.inspect()
	require.Equal(t, "key-2", m.keys().Active)

	// Without a new condition the compaction would be skipped after a restart of the Operator
	m.propagate()
	m.ctx.down, m.r.metaEncryption.next = true, time.Time{}
	require.Equal(t, errMetaTestDown, m.r.EnsureMetaEncryption(t.Context(), m.cache()))
	require.Equal(t, map[string]string{"a": "key-1"}, m.store.objects)
}

func Test_MetaEncryption_ObjectLeft(t *testing.T) {
	for name, c := range map[string]struct {
		active, format, reason, done string
	}{
		"rotation":     {"key-2", "wrapped with key key-2", "Rotating", "Wrapped"},
		"switched off": {"", "in the old format", "Disabling", "Disabled"},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMetaTest(t)
			on := c.active != ""
			*features.MetaEncryption().EnabledPointer() = on
			m.store.objects, m.store.damaged = map[string]string{"a": "key-1", "b": "key-1"}, "b"
			m.wrapped("key-1")
			m.createSecret(map[string][]byte{"key-1": make([]byte, 32), "key-2": make([]byte, 32), pbImplMetaV1.SealActive: []byte(c.active)})
			m.inspect()
			m.propagate()
			status := util.BoolSwitch(on, core.ConditionTrue, core.ConditionFalse)
			m.requireCondition(status, c.reason, "0 of 2 objects are "+c.format)

			m.requireCondition(core.ConditionFalse, "Objects Left", "1 of 2 objects are "+c.format)
			updates := m.ctx.updates
			m.requireCondition(core.ConditionFalse, "Objects Left", "1 of 2 objects are "+c.format)
			m.requirePause(time.Minute)
			require.Equal(t, updates, m.ctx.updates, "the condition does not change with every try")
			require.Equal(t, map[string]string{"a": c.active, "b": "key-1"}, m.store.objects)

			delete(m.store.objects, "b")
			m.requireCondition(status, c.done, "1 objects are "+c.format)
			require.Equal(t, util.BoolSwitch(on, 1, 0), m.store.compacted)
		})
	}
}

func Test_MetaEncryption_ObjectLeft_ForeignKey_SwitchedOff(t *testing.T) {
	m := newMetaTest(t)
	*features.MetaEncryption().EnabledPointer() = false
	m.store.objects = map[string]string{"a": "", "b": "foreign"}
	m.createSecret(map[string][]byte{"key-1": make([]byte, 32), pbImplMetaV1.SealActive: {}})
	m.inspect()
	m.propagate()
	m.requireCondition(core.ConditionFalse, "Objects Left", "1 of 2 objects are in the old format, Secret db-meta-encryption has no key for 1 of them")
}

func Test_MetaEncryption_Rotation_KeyInUseDeleted(t *testing.T) {
	m := newMetaTest(t)
	m.store.objects = map[string]string{"a": "key-2"}
	m.wrapped("key-2")
	m.createSecret(map[string][]byte{"key-1": make([]byte, 32), pbImplMetaV1.SealActive: []byte("key-2")})
	m.pod(metaPod("service", "operator:previous", true))

	// Nothing can be stored with the old entry. The sidecars use the other key only after all of them have it.
	const left = "0 of 1 objects are wrapped with key key-1, Secret db-meta-encryption has no key for 1 of them"
	for _, active := range []string{"", "key-1"} {
		m.requireCondition(core.ConditionFalse, "Objects Left", left+waiting)
		require.Equal(t, active, m.keys().Active)
		m.propagate()
	}
	m.requireCondition(core.ConditionFalse, "Objects Left", left)
	require.Equal(t, map[string]string{"a": "key-2"}, m.store.objects)

	m.updateSecret(func(data map[string][]byte) { data["key-2"] = make([]byte, 32) })
	for _, active := range []string{"key-1", "key-2"} {
		m.requireCondition(core.ConditionFalse, "Enabling", "1 of 1 objects are wrapped with key key-2"+waiting)
		require.Equal(t, active, m.keys().Active)
		m.propagate()
	}
	m.requireCondition(core.ConditionTrue, "Wrapped", "1 objects are wrapped with key key-2")
}

func Test_MetaEncryption_SwitchedOnWithExpiredKey(t *testing.T) {
	m := newMetaTest(t, "a")
	old := metaKeyID(year)
	m.createSecret(map[string][]byte{old: make([]byte, 32), pbImplMetaV1.SealActive: {}})

	m.inspect()
	id := m.newest()
	require.NotEqual(t, old, id)
	for _, active := range []string{"", id} {
		m.requireCondition(core.ConditionFalse, "Enabling", "0 of 1 objects are wrapped with key "+id+waiting)
		require.Equal(t, active, m.keys().Active)
		m.propagate()
	}
	m.inspect()
	require.Equal(t, map[string]string{"a": id}, m.store.objects)
	require.Len(t, m.keys().Keys, 2)
}

func Test_MetaEncryption_CentralVolume(t *testing.T) {
	m := newMetaTest(t, "a")
	member := &MemberArangoDPod{context: m.ctx}
	volume := func() *core.Volume {
		m.cache()
		v, _ := member.metaKeysVolume()
		return v
	}

	central := func(enabled bool) {
		for _, f := range []features.Feature{features.CentralServices(), features.GatewayIntegration(), features.JWTRotation(), features.JWTAsymmetricKey(), features.Gateway()} {
			feature(t, f, enabled)
		}
	}
	central(true)
	require.Nil(t, volume(), "no Secret yet")

	m.inspect()
	central(false)
	require.Nil(t, volume(), "without central services the member does not serve Meta V1")
	central(true)
	require.Equal(t, &core.Volume{Name: "meta-encryption", VolumeSource: core.VolumeSource{Secret: &core.SecretVolumeSource{SecretName: metaTestSecret}}}, volume())

	c, volumes, err := member.createServingSidecarExporter()
	require.NoError(t, err)
	require.Contains(t, c.Command, "--meta.v1.keys=/secrets/meta-encryption")
	require.Contains(t, c.VolumeMounts, core.VolumeMount{Name: "meta-encryption", MountPath: "/secrets/meta-encryption", ReadOnly: true})
	require.Contains(t, volumes, *volume())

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
