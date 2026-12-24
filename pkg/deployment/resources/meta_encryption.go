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
	goHttp "net/http"
	"slices"
	"sort"
	goStrings "strings"
	"time"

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
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil"
	inspectorInterface "github.com/arangodb/kube-arangodb/pkg/util/k8sutil/inspector"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/patcher"
)

const (
	metaEncryptionInterval = time.Minute
	metaEncryptionRetry    = 10 * time.Second
	// metaEncryptionPropagation is longer than the kubelet needs to update a mounted Secret.
	metaEncryptionPropagation = 3 * time.Minute

	metaEncryptionNamedPods = 10
)

// metaEncryption is the in-memory state between two inspections.
type metaEncryption struct {
	next, switched time.Time

	store func(ctx context.Context) (metaStore, error)
}

// propagated tells if every sidecar had the time to see the last change of the active key. After a restart of the
// Operator the time of that change is not known, so the wait starts again.
func (m *metaEncryption) propagated() bool {
	if m.switched.IsZero() {
		m.switched = time.Now()
	}

	return time.Since(m.switched) >= metaEncryptionPropagation
}

// metaStore is the collection with the objects of Meta V1.
type metaStore interface {
	KeyIDs(ctx context.Context) (map[string]int, error)
	Reseal(ctx context.Context, keys pbImplMetaV1.SealKeys) (int, error)
	Compact(ctx context.Context) error
}

type metaCollection struct {
	adbDriverV2.Collection

	conn adbDriverV2Connection.Connection
}

func (m metaCollection) KeyIDs(ctx context.Context) (map[string]int, error) {
	return pbImplMetaV1.KeyIDs(ctx, m.Collection)
}

func (m metaCollection) Reseal(ctx context.Context, keys pbImplMetaV1.SealKeys) (int, error) {
	return pbImplMetaV1.Reseal(ctx, m.Collection, keys)
}

// Compact removes the old versions of the objects from the data files, and the flush removes them from the write-ahead log.
func (m metaCollection) Compact(ctx context.Context) error {
	if _, err := m.Collection.Compact(ctx); err != nil {
		return err
	}

	return arangod.PutRequest[struct{}, any](ctx, m.conn, struct{}{}, "_admin", "wal", "flush").
		Query("waitForSync", "true").Query("waitForCollector", "true").Do(ctx).AcceptCode(goHttp.StatusOK).Evaluate()
}

// emptyMetaStore stands for a deployment where Meta V1 was never used.
type emptyMetaStore struct{}

func (emptyMetaStore) KeyIDs(context.Context) (map[string]int, error)             { return nil, nil }
func (emptyMetaStore) Reseal(context.Context, pbImplMetaV1.SealKeys) (int, error) { return 0, nil }
func (emptyMetaStore) Compact(context.Context) error                              { return nil }

func (r *Resources) metaStore(ctx context.Context) (metaStore, error) {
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

// metaKeysSecret returns the Secret to mount. The mount stays while the Secret exists, also with the feature disabled, so
// that wrapped objects can be read until the old format is back.
func metaKeysSecret(deployment string, status api.DeploymentStatus, cachedStatus inspectorInterface.Inspector) string {
	name := integrationsSidecar.MetaKeysSecretName(deployment)

	if _, exists := cachedStatus.Secret().V1().GetSimple(name); exists {
		return name
	}

	if _, known := status.Conditions.Get(api.ConditionTypeMetaEncrypted); known && features.MetaEncryption().Enabled() {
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

// EnsureMetaEncryption lets the sidecars wrap new objects as soon as all of them can read wrapped ones, keeps the stored
// objects wrapped and reports the state. With the feature disabled it writes the old format back.
func (r *Resources) EnsureMetaEncryption(ctx context.Context, cachedStatus inspectorInterface.Inspector) error {
	if time.Now().Before(r.metaEncryption.next) {
		return nil
	}

	store, err := r.metaEncryption.store(ctx)
	if err != nil {
		// The database is not up, there is nothing to report yet.
		return nil
	}

	r.metaEncryption.next = time.Now().Add(metaEncryptionRetry)

	done, err := r.ensureMetaEncryption(ctx, cachedStatus, store)
	if done && err == nil {
		r.metaEncryption.next = time.Now().Add(metaEncryptionInterval)
	}

	return err
}

func (r *Resources) ensureMetaEncryption(ctx context.Context, cachedStatus inspectorInterface.Inspector, store metaStore) (bool, error) {
	enabled := features.MetaEncryption().Enabled()
	name := integrationsSidecar.MetaKeysSecretName(r.context.GetAPIObject().GetName())
	secret, exists := cachedStatus.Secret().V1().GetSimple(name)

	if !exists && !enabled {
		if _, known := r.context.GetStatus().Conditions.Get(api.ConditionTypeMetaEncrypted); !known {
			return true, nil
		}
	}

	ids, err := store.KeyIDs(ctx)
	if err != nil {
		return false, err
	}

	if !exists {
		if n := countMetaObjects(ids) - ids[""]; n > 0 {
			return false, r.reportMetaEncryption(ctx, false, "Key Missing", "Secret %s is missing and %d objects need it. Restore the Secret, a new key cannot read them", name, n)
		}

		return false, nil
	}

	keys := pbImplMetaV1.NewSealKeys(secret.Data)
	_, marker := secret.Data[pbImplMetaV1.SealActive]

	if enabled && keys.Active == "" {
		id, err := keys.Newest()
		if err != nil {
			return false, r.reportMetaEncryption(ctx, false, "Key Invalid", "Secret %s: %s", name, err.Error())
		}

		if !marker {
			// The Secret comes from the customer. Without this entry the sidecars refuse to store a secret.
			return false, r.setActiveMetaKey(ctx, cachedStatus, secret, "")
		}

		if pods := metaPodsWithoutKey(cachedStatus.Pod().V1().ListSimple(), r.context.GetAPIObject().GetName(), name, r.context.GetOperatorImage()); len(pods) > 0 {
			return false, r.reportMetaEncryption(ctx, false, "Waiting For Pods", "%d objects are not wrapped. Restart these pods, their sidecar cannot read wrapped objects: %s", ids[""], joinMetaPods(pods))
		}

		if !r.metaProfilesAccepted(cachedStatus) {
			return false, r.reportMetaEncryption(ctx, false, "Waiting For Profiles", "New pods do not get the key yet")
		}

		r.metaEncryption.switched = time.Now()

		return false, r.setActiveMetaKey(ctx, cachedStatus, secret, id)
	}

	if !enabled && (keys.Active != "" || !marker) {
		r.metaEncryption.switched = time.Now()

		return false, r.setActiveMetaKey(ctx, cachedStatus, secret, "")
	}

	changed, resealErr := store.Reseal(ctx, keys)
	if changed > 0 {
		r.log.Int("objects", changed).Bool("wrapped", enabled).Info("Meta objects rewritten")

		// The old version of the objects stays in the files of the database until they are compacted.
		if err := store.Compact(ctx); err != nil {
			return false, err
		}

		if ids, err = store.KeyIDs(ctx); err != nil {
			return false, err
		}
	}

	if resealErr != nil {
		r.log.Err(resealErr).Warn("Some meta objects cannot be rewritten")
	}

	plain, lost := ids[""], 0
	for id, n := range ids {
		if _, ok := keys.Keys[id]; !ok && id != "" {
			lost += n
		}
	}

	if enabled {
		if plain > 0 || lost > 0 {
			return false, r.reportMetaEncryption(ctx, false, "Objects Left", "%d objects are not wrapped, %d objects need a key that Secret %s does not have", plain, lost, name)
		}

		msg := fmt.Sprintf("%d objects are wrapped", countMetaObjects(ids))
		if pods := metaPodsWithoutKey(cachedStatus.Pod().V1().ListSimple(), r.context.GetAPIObject().GetName(), name, ""); len(pods) > 0 {
			msg = fmt.Sprintf("%s. Restart these pods, their sidecar cannot read them: %s", msg, joinMetaPods(pods))
		}

		if !r.context.GetStatus().Conditions.IsTrue(api.ConditionTypeMetaEncrypted) {
			if !r.metaEncryption.propagated() {
				return false, r.reportMetaEncryption(ctx, false, "Enabling", "%s. Waiting until all sidecars wrap new ones", msg)
			}

			// An earlier run may have stopped between the rewrite and the compaction.
			if err := store.Compact(ctx); err != nil {
				return false, err
			}
		}

		return true, r.reportMetaEncryption(ctx, true, "Wrapped", "%s", msg)
	}

	if n := countMetaObjects(ids) - plain; n > 0 {
		return false, r.reportMetaEncryption(ctx, false, "Disabling", "%d objects are still wrapped, %d of them need a key that Secret %s does not have", n, lost, name)
	}

	if !r.metaEncryption.propagated() {
		return false, r.reportMetaEncryption(ctx, false, "Disabling", "Waiting until no sidecar wraps objects anymore")
	}

	return true, r.reportMetaEncryption(ctx, false, "Disabled", "No object is wrapped")
}

func (r *Resources) reportMetaEncryption(ctx context.Context, ok bool, reason, format string, args ...any) error {
	return r.context.WithStatusUpdate(ctx, func(s *api.DeploymentStatus) bool {
		return s.Conditions.Update(api.ConditionTypeMetaEncrypted, ok, reason, fmt.Sprintf(format, args...))
	})
}

// setActiveMetaKey names the key for new objects. With an empty id the sidecars write the old format.
func (r *Resources) setActiveMetaKey(ctx context.Context, cachedStatus inspectorInterface.Inspector, secret *core.Secret, id string) error {
	_, _, err := patcher.Patcher[*core.Secret](ctx, cachedStatus.SecretsModInterface().V1(), secret, meta.PatchOptions{}, func(in *core.Secret) []patch.Item {
		return []patch.Item{patch.ItemAdd(patch.NewPath("data", pbImplMetaV1.SealActive), []byte(id))}
	})
	if err != nil {
		return err
	}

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

func countMetaObjects(ids map[string]int) int {
	var n int
	for _, c := range ids {
		n += c
	}

	return n
}
