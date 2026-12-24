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
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"maps"
	goHttp "net/http"
	"slices"
	"sort"
	goStrings "strings"
	"time"

	"google.golang.org/protobuf/types/known/anypb"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	adbDriverV2 "github.com/arangodb/go-driver/v2/arangodb"
	adbDriverV2Shared "github.com/arangodb/go-driver/v2/arangodb/shared"
	adbDriverV2Connection "github.com/arangodb/go-driver/v2/connection"

	pbImplMetaV1 "github.com/arangodb/kube-arangodb/integrations/meta/v1"
	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	schedulerApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1"
	schedulerContainerApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1/container"
	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
	"github.com/arangodb/kube-arangodb/pkg/deployment/features"
	"github.com/arangodb/kube-arangodb/pkg/deployment/patch"
	integrationsSidecar "github.com/arangodb/kube-arangodb/pkg/integrations/sidecar"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/arangod"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/globals"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil"
	inspectorInterface "github.com/arangodb/kube-arangodb/pkg/util/k8sutil/inspector"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/patcher"
)

const (
	metaEncryptionInterval = time.Minute
	metaEncryptionRetry    = 10 * time.Second
	// metaEncryptionTimeout keeps a database that does not answer from stopping the rest of the reconciliation.
	metaEncryptionTimeout = 30 * time.Second
	// metaEncryptionPropagation is longer than the kubelet needs to update a mounted Secret.
	metaEncryptionPropagation = 3 * time.Minute
	// metaEncryptionKeyAge is the default rotation period of AWS KMS.
	metaEncryptionKeyAge = 365 * 24 * time.Hour

	// metaEncryptionKeyTime starts the id of every key made by the Operator, so the newest one is the last by name.
	metaEncryptionKeyTime = "20060102T150405Z"

	metaEncryptionNamedPods = 10
)

// metaEncryption is the in-memory state between two inspections.
type metaEncryption struct {
	next, changed time.Time

	secret map[string][]byte

	store func(ctx context.Context) (metaStore, error)
}

// propagated tells if every sidecar had the time to see the last change of the Secret. After a restart of the Operator
// the time of that change is not known, so the wait starts again.
func (m *metaEncryption) propagated(secret map[string][]byte) bool {
	if m.changed.IsZero() || !maps.EqualFunc(m.secret, secret, bytes.Equal) {
		m.secret, m.changed = secret, time.Now()
	}

	return time.Since(m.changed) >= metaEncryptionPropagation
}

func newMetaKey() (string, []byte) {
	// Read never returns an error
	id, key := make([]byte, 8), make([]byte, 32)
	_, _ = rand.Read(id)
	_, _ = rand.Read(key)

	return time.Now().UTC().Format(metaEncryptionKeyTime) + "-" + hex.EncodeToString(id), key
}

// metaKeyExpired tells if a newer key has to follow. Keys with other names are replaced by the customer, not by age.
func metaKeyExpired(id string) bool {
	created, _, _ := goStrings.Cut(id, "-")
	t, err := time.Parse(metaEncryptionKeyTime, created)

	return err == nil && time.Since(t) >= metaEncryptionKeyAge
}

// metaStore is the collection with the objects of Meta V1.
type metaStore interface {
	KeyIDs(ctx context.Context) (map[string][]string, error)
	Reseal(ctx context.Context, keys pbImplMetaV1.SealKeys, documents []string) (int, error)
	Compact(ctx context.Context) error
}

type metaCollection struct {
	adbDriverV2.Collection

	conn adbDriverV2Connection.Connection
}

func (m metaCollection) KeyIDs(ctx context.Context) (map[string][]string, error) {
	ctx, cancel := globals.GetGlobalTimeouts().ArangoD().WithTimeout(ctx)
	defer cancel()

	return pbImplMetaV1.KeyIDs(ctx, m.Collection)
}

func (m metaCollection) Reseal(ctx context.Context, keys pbImplMetaV1.SealKeys, documents []string) (int, error) {
	return pbImplMetaV1.Reseal(ctx, m.Collection, keys, documents)
}

// Compact drops the previous versions of rewritten objects, the flush does the same for the write-ahead log.
func (m metaCollection) Compact(ctx context.Context) error {
	if _, err := m.Collection.Compact(ctx); err != nil {
		return err
	}

	return arangod.PutRequest[struct{}, any](ctx, m.conn, struct{}{}, "_admin", "wal", "flush").
		Query("waitForSync", "true").Query("waitForCollector", "true").Do(ctx).AcceptCode(goHttp.StatusOK).Evaluate()
}

// emptyMetaStore stands for a deployment where Meta V1 was never used.
type emptyMetaStore struct{}

func (emptyMetaStore) KeyIDs(context.Context) (map[string][]string, error) { return nil, nil }
func (emptyMetaStore) Reseal(context.Context, pbImplMetaV1.SealKeys, []string) (int, error) {
	return 0, nil
}
func (emptyMetaStore) Compact(context.Context) error { return nil }

func (r *Resources) metaStore(ctx context.Context) (metaStore, error) {
	// A database that does not answer is noticed here, before the longer calls.
	ctx, cancel := globals.GetGlobalTimeouts().ArangoD().WithTimeout(ctx)
	defer cancel()

	client, err := r.context.GetMembersState().State().GetDatabaseClient()
	if err != nil {
		return nil, err
	}

	db, err := client.GetDatabase(ctx, "_system", nil)
	if err != nil {
		return nil, err
	}

	col, err := db.GetCollection(ctx, "_meta_store", nil)
	if adbDriverV2Shared.IsNotFound(err) {
		return emptyMetaStore{}, nil
	} else if err != nil {
		return nil, err
	}

	return metaCollection{Collection: col, conn: client.Connection()}, nil
}

// metaKeysNeeded tells if stored objects name a platform key. Before the bootstrap there is no database to ask.
func (r *Resources) metaKeysNeeded(ctx context.Context) (bool, error) {
	if !r.context.GetStatus().Conditions.IsTrue(api.ConditionTypeBootstrapCompleted) {
		return false, nil
	}

	ctx, cancel := globals.GetGlobalTimeouts().ArangoD().WithTimeout(ctx)
	defer cancel()

	store, err := r.metaEncryption.store(ctx)
	if err != nil {
		return true, err
	}

	ids, err := store.KeyIDs(ctx)
	if err != nil {
		return true, err
	}

	delete(ids, "")

	return len(ids) > 0, nil
}

// metaKeysSecret returns the Secret to mount. The mount stays while the Secret exists, and without it until the old format
// is back. Otherwise the pods are replaced, and the running ones are the last that have the keys.
func metaKeysSecret(deployment string, status api.DeploymentStatus, cachedStatus inspectorInterface.Inspector) string {
	name := integrationsSidecar.MetaKeysSecretName(deployment)

	if _, exists := cachedStatus.Secret().V1().GetSimple(name); exists {
		return name
	}

	if c, known := status.Conditions.Get(api.ConditionTypeMetaEncrypted); known && c.Reason != "Disabled" {
		return name
	}

	return ""
}

// metaKeysVolume mounts the platform keys into the central sidecar. The database has to start without the Secret, but a
// running pod keeps its key only as long as the volume is not optional.
func (m *MemberArangoDPod) metaKeysVolume() (*core.Volume, core.VolumeMount) {
	if !features.CentralServices().Enabled() {
		return nil, core.VolumeMount{}
	}

	cachedStatus := m.context.ACS().CurrentClusterCache()

	name := metaKeysSecret(m.context.GetName(), m.context.GetStatus(), cachedStatus)
	if name == "" {
		return nil, core.VolumeMount{}
	}

	volume, mount := integrationsSidecar.MetaKeysVolume(name)
	if _, exists := cachedStatus.Secret().V1().GetSimple(name); !exists {
		volume.Secret.Optional = util.NewType(true)
	}

	return &volume, mount
}

// EnsureMetaEncryption brings all objects with a secret under the newest key, or back to the old format with the feature
// disabled. The sidecars get the time to see a change of the Secret first, before that some of them cannot read the result.
func (r *Resources) EnsureMetaEncryption(ctx context.Context, cachedStatus inspectorInterface.Inspector) error {
	if time.Now().Before(r.metaEncryption.next) {
		return nil
	}

	ctx, cancel := context.WithTimeout(ctx, metaEncryptionTimeout)
	defer cancel()

	done, err := r.ensureMetaEncryption(ctx, cachedStatus)

	r.metaEncryption.next = time.Now().Add(util.BoolSwitch(done, metaEncryptionInterval, metaEncryptionRetry))

	return err
}

func (r *Resources) ensureMetaEncryption(ctx context.Context, cachedStatus inspectorInterface.Inspector) (bool, error) {
	deployment, enabled := r.context.GetAPIObject().GetName(), features.MetaEncryption().Enabled()
	name := integrationsSidecar.MetaKeysSecretName(deployment)
	secret, exists := cachedStatus.Secret().V1().GetSimple(name)
	c, known := r.context.GetStatus().Conditions.Get(api.ConditionTypeMetaEncrypted)

	if !exists && !enabled && !known {
		return true, nil
	}

	store, err := r.metaEncryption.store(ctx)
	if err != nil {
		// The database is not up, there is nothing to report yet.
		return false, nil
	}

	ids, err := store.KeyIDs(ctx)
	if err != nil {
		return false, err
	}

	var total int
	for _, documents := range ids {
		total += len(documents)
	}

	if !exists {
		// The sidecars may have missed the last change, so the wait starts again when the Secret is back.
		r.metaEncryption.changed = time.Time{}

		if n := total - len(ids[""]); n > 0 {
			return true, r.reportMetaEncryption(ctx, false, "Key Missing", "Secret %s is missing and %d objects need it. Restore the Secret, a new key cannot read them", name, n)
		}

		if enabled {
			// The new Secret is not in the cache yet. A condition would mean that its active entry was checked.
			return false, nil
		}

		return true, r.reportMetaEncryption(ctx, false, "Disabled", "%d objects are in the old format", total)
	}

	keys := pbImplMetaV1.NewSealKeys(secret.Data)
	propagated := r.metaEncryption.propagated(secret.Data)

	// All objects have to get under this key, or into the old format while it is empty.
	var next string

	// The sidecars can write the old format at any time. This is also the way out when they cannot store an object with this
	// entry, or when the customer or an earlier deployment filled it in, because a key needs the checks below first.
	if _, err := keys.Seal("", &anypb.Any{}); err != nil || (keys.Active != "" && (!enabled || !known || c.Reason == "Disabled")) {
		return false, r.setMetaKey(ctx, cachedStatus, secret, pbImplMetaV1.SealActive, []byte{})
	}

	if enabled {
		if next, err = keys.Newest(); err != nil {
			return true, r.reportMetaEncryption(ctx, false, "Key Invalid", "Secret %s: %s", name, err.Error())
		}

		// Another controller would write its own copy of the Secret back, without the new key.
		if metaKeyExpired(next) && len(secret.GetOwnerReferences()) == 0 {
			id, key := newMetaKey()

			return false, r.setMetaKey(ctx, cachedStatus, secret, id, key)
		}

		if keys.Active == "" || len(ids[""]) > 0 {
			// Before the first object is wrapped, a pod can have the key and still a sidecar that does not know it.
			image := util.BoolSwitch(keys.Active == "" && len(ids[""]) == total, r.context.GetOperatorImage(), "")

			if pods := metaPodsWithoutKey(cachedStatus.Pod().V1().ListSimple(), deployment, name, image); len(pods) > 0 {
				return false, r.reportMetaEncryption(ctx, false, "Waiting For Pods", "%d objects are not wrapped. Restart these pods, their sidecar cannot read wrapped objects: %s", len(ids[""]), joinMetaPods(pods))
			}

			if !r.metaProfilesAccepted(cachedStatus) {
				return false, r.reportMetaEncryption(ctx, false, "Waiting For Profiles", "New pods do not get the key yet")
			}
		}
	}

	if keys.Active != next && propagated {
		return false, r.setMetaKey(ctx, cachedStatus, secret, pbImplMetaV1.SealActive, []byte(next))
	}

	var left []string
	var lost int
	for id, documents := range ids {
		if _, ok := keys.Keys[id]; !ok && id != "" {
			lost += len(documents)
			// One is enough to have the name of the missing key in the log
			documents = documents[:1]
		}
		if id != next {
			left = append(left, documents...)
		}
	}

	format := util.BoolSwitch(enabled, "wrapped with key "+next, "in the old format")
	state := fmt.Sprintf("%d of %d objects are %s", len(ids[next]), total, format)

	ok, reason := enabled && c.IsTrue() && lost+len(ids[""]) == 0, "Enabling"
	switch {
	case lost > 0:
		reason, state = "Objects Left", fmt.Sprintf("%s, Secret %s has no key for %d of them", state, name, lost)
	case !enabled:
		reason = "Disabling"
	case ok:
		reason = "Rotating"
	}

	final := util.BoolSwitch(enabled, "Wrapped", "Disabled")
	done := c.Reason == final && c.Hash == next && keys.Active == next

	if !propagated && !done {
		return false, r.reportMetaEncryption(ctx, ok, reason, "%s. Waiting until all sidecars have the current Secret", state)
	}

	if len(left) > 0 {
		if c.Reason != "Objects Left" {
			// This also removes the hash, so the compaction below follows even if the Operator stops in between.
			if err := r.reportMetaEncryption(ctx, ok, reason, "%s", state); err != nil {
				return false, err
			}
		}

		changed, err := store.Reseal(ctx, keys, left)
		if err != nil {
			r.log.Err(err).Warn("Some meta objects cannot be rewritten")

			if changed == 0 {
				return true, r.reportMetaEncryption(ctx, false, "Objects Left", "%s", state)
			}
		}

		r.log.Int("objects", changed).Str("key", next).Info("Meta objects rewritten")

		return false, nil
	}

	if enabled && !done {
		if err := store.Compact(ctx); err != nil {
			return false, err
		}
	}

	msg := fmt.Sprintf("%d objects are %s", total, format)
	if pods := metaPodsWithoutKey(cachedStatus.Pod().V1().ListSimple(), deployment, name, ""); enabled && len(pods) > 0 {
		msg = fmt.Sprintf("%s. Restart these pods, their sidecar cannot read them: %s", msg, joinMetaPods(pods))
	}

	return true, r.context.WithStatusUpdate(ctx, func(s *api.DeploymentStatus) bool {
		// The hash is the key for which everything is done.
		return s.Conditions.UpdateWithHash(api.ConditionTypeMetaEncrypted, enabled, final, msg, next)
	})
}

func (r *Resources) reportMetaEncryption(ctx context.Context, ok bool, reason, format string, args ...any) error {
	return r.context.WithStatusUpdate(ctx, func(s *api.DeploymentStatus) bool {
		return s.Conditions.Update(api.ConditionTypeMetaEncrypted, ok, reason, fmt.Sprintf(format, args...))
	})
}

// setMetaKey changes one entry of the Secret. With an empty active entry the sidecars write the old format.
func (r *Resources) setMetaKey(ctx context.Context, cachedStatus inspectorInterface.Inspector, secret *core.Secret, entry string, value []byte) error {
	_, _, err := patcher.Patcher[*core.Secret](ctx, cachedStatus.SecretsModInterface().V1(), secret, meta.PatchOptions{}, func(in *core.Secret) []patch.Item {
		if len(in.Data) == 0 {
			// This replaces all entries, so it must not apply when somebody has added a key in the meantime
			return []patch.Item{
				patch.ItemAdd(patch.NewPath("metadata", "resourceVersion"), in.GetResourceVersion()),
				patch.ItemAdd(patch.NewPath("data"), map[string][]byte{entry: value}),
			}
		}

		return []patch.Item{patch.ItemAdd(patch.NewPath("data", entry), value)}
	})
	if err != nil {
		return err
	}

	r.log.Str("secret", secret.GetName()).Str("entry", entry).Info("Meta keys updated")

	return errors.Reconcile()
}

// metaProfilesAccepted tells if the webhook gives new pods the key and a sidecar that knows how to use it. The two come
// from different profiles, which are accepted one after the other.
func (r *Resources) metaProfilesAccepted(cachedStatus inspectorInterface.Inspector) bool {
	if r.context.GetStatus().Conditions.IsTrue(api.ConditionTypeGatewaySidecarEnabled) {
		// New pods use the central sidecar
		return true
	}

	profiles, err := cachedStatus.ArangoProfile().V1()
	if err != nil {
		return false
	}

	deployment := r.context.GetAPIObject().GetName()

	sidecar, ok := profiles.GetSimple(fmt.Sprintf("%s-int", deployment))
	if !ok || acceptedIntegration(sidecar).GetImage().GetImage() != r.context.GetOperatorImage() {
		return false
	}

	metaV1, ok := profiles.GetSimple(fmt.Sprintf("%s-int-%s-%s", deployment, utilConstants.ProfilesIntegrationMeta, utilConstants.ProfilesIntegrationV1))
	if !ok {
		return false
	}

	mounts := acceptedIntegration(metaV1).GetVolumeMounts()

	return mounts != nil && slices.ContainsFunc(mounts.VolumeMounts, func(m core.VolumeMount) bool {
		return m.Name == shared.MetaKeysVolumeName
	})
}

// acceptedIntegration returns the sidecar of the template that the webhook applies.
func acceptedIntegration(p *schedulerApi.ArangoProfile) *schedulerContainerApi.Container {
	if p.Status.Accepted == nil {
		return nil
	}

	if t := p.Status.Accepted.Template.GetContainer(); t != nil {
		if c, ok := t.Containers[shared.IntegrationContainerName]; ok {
			return &c
		}
	}

	return nil
}

// metaPodsWithoutKey names the pods which serve Meta V1 and cannot read wrapped objects. The released sidecar ignores the
// mount, so with an image given the sidecar has to use it, too.
func metaPodsWithoutKey(pods []*core.Pod, deployment, secret, image string) []string {
	var names []string

	for _, p := range pods {
		if p.Status.Phase == core.PodSucceeded || p.Status.Phase == core.PodFailed {
			continue
		}

		labels := p.GetLabels()
		if d := util.FirstNotDefault(labels[utilConstants.ProfilesDeployment], labels[k8sutil.LabelKeyArangoDeployment]); d != "" && d != deployment {
			continue
		}

		for _, c := range append(slices.Clone(p.Spec.InitContainers), p.Spec.Containers...) {
			if servesMetaV1(c) && (!mountsMetaKeys(p, c, secret) || (image != "" && c.Image != image)) {
				names = append(names, p.GetName())
			}
		}
	}

	sort.Strings(names)

	return names
}

func servesMetaV1(c core.Container) bool {
	return slices.Contains(c.Command, "--central=true") ||
		slices.ContainsFunc(c.Env, func(e core.EnvVar) bool { return e.Name == "INTEGRATION_META_V1" && e.Value == "true" })
}

func mountsMetaKeys(p *core.Pod, c core.Container, secret string) bool {
	return slices.ContainsFunc(c.VolumeMounts, func(m core.VolumeMount) bool {
		return slices.ContainsFunc(p.Spec.Volumes, func(v core.Volume) bool {
			return v.Name == m.Name && v.Secret != nil && v.Secret.SecretName == secret
		})
	})
}

func joinMetaPods(names []string) string {
	if n := len(names) - metaEncryptionNamedPods; n > 0 {
		return fmt.Sprintf("%s and %d more", goStrings.Join(names[:metaEncryptionNamedPods], ", "), n)
	}

	return goStrings.Join(names, ", ")
}
