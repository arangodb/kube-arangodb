//
// DISCLAIMER
//
// Copyright 2016-2026 ArangoDB GmbH, Cologne, Germany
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

package deployment

import (
	"context"
	goStrings "strings"
	"time"

	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	schedulerApiv1beta1 "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1"
	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
	"github.com/arangodb/kube-arangodb/pkg/deployment/pod"
	"github.com/arangodb/kube-arangodb/pkg/deployment/resources"
	"github.com/arangodb/kube-arangodb/pkg/handlers/utils"
	"github.com/arangodb/kube-arangodb/pkg/logging"
	"github.com/arangodb/kube-arangodb/pkg/util"
	"github.com/arangodb/kube-arangodb/pkg/util/arangod"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/globals"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil"
	inspectorInterface "github.com/arangodb/kube-arangodb/pkg/util/k8sutil/inspector"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/interfaces"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/kerrors"
	kresources "github.com/arangodb/kube-arangodb/pkg/util/k8sutil/resources"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/tolerations"
)

// imageIDPodMaxAge defines the time after which the Image ID Pod is recreated if the image has not been identified.
const imageIDPodMaxAge = 30 * time.Minute

var _ interfaces.PodCreator = &ImageUpdatePod{}
var _ interfaces.ContainerCreator = &ContainerIdentity{}

// ImageUpdatePod describes how to launch the ID ArangoD POD.
type ImageUpdatePod struct {
	spec             api.DeploymentSpec
	status           api.DeploymentStatus
	apiObject        k8sutil.APIObject
	containerCreator *ArangoDIdentity
}

// ContainerIdentity helps to resolve the container identity, e.g.: image ID, version of the entrypoint.
type ContainerIdentity struct {
	ID              *api.ServerIDGroupSpec
	image           string
	imagePullPolicy core.PullPolicy
}

// ArangoDIdentity helps to resolve the ArangoD identity, e.g.: image ID, version of the entrypoint.
type ArangoDIdentity struct {
	interfaces.ContainerCreator
	input     pod.Input
	ID        *api.ServerIDGroupSpec
	License   *string
	ipAddress string
}

// GatewayIdentity helps to resolve the Gateway identity, e.g.: image ID, version of the entrypoint.
type GatewayIdentity struct {
	interfaces.ContainerCreator
}

type imagesBuilder struct {
	Log            logging.Logger
	Context        resources.Context
	APIObject      k8sutil.APIObject
	Spec           api.DeploymentSpec
	Status         api.DeploymentStatus
	UpdateCRStatus func(status api.DeploymentStatus) error
}

// ensureImages creates pods needed to detect ImageID for specified images.
// Returns: retrySoon, error
func (d *Deployment) ensureImages(ctx context.Context, apiObject *api.ArangoDeployment, cachedStatus inspectorInterface.Inspector) (bool, bool, error) {
	status := d.GetStatus()
	ib := imagesBuilder{
		Context:   d,
		APIObject: apiObject,
		Spec:      apiObject.GetAcceptedSpec(),
		Status:    status,
		Log:       d.log,
		UpdateCRStatus: func(status api.DeploymentStatus) error {
			if err := d.UpdateStatus(ctx, status); err != nil {
				return errors.WithStack(err)
			}
			return nil
		},
	}
	retrySoon, exists, err := ib.Run(ctx, cachedStatus)
	if err != nil {
		return retrySoon, exists, errors.WithStack(err)
	}
	return retrySoon, exists, nil
}

// Run creates pods needed to detect ImageID for specified images and puts the found
// image ID's into the status.Images list.
// Returns: retrySoon, error
func (ib *imagesBuilder) Run(ctx context.Context, cachedStatus inspectorInterface.Inspector) (bool, bool, error) {
	// Check ArangoDB image
	if _, found := ib.Status.Images.GetByImage(ib.Spec.GetImage()); !found {
		// We need to find the image ID for the ArangoDB image
		retrySoon, err := ib.fetchArangoDBImageIDAndVersion(ctx, cachedStatus, ib.Spec.GetImage())
		if err != nil {
			return retrySoon, false, errors.WithStack(err)
		}
		return retrySoon, false, nil
	}

	return false, true, nil
}

// fetchArangoDBImageIDAndVersion checks a running pod for fetching the ID of the given image.
// When no pod exists, it is created, otherwise the ID is fetched & version detected.
// Returns: retrySoon, error
func (ib *imagesBuilder) fetchArangoDBImageIDAndVersion(ctx context.Context, cachedStatus inspectorInterface.Inspector, image string) (bool, error) {
	role := api.ServerGroupImageDiscovery.AsRole()
	id := util.ShortHash([]byte(image))
	podName := k8sutil.CreatePodName(ib.APIObject.GetName(), role, id, "")
	log := ib.Log.
		Str("pod", podName).
		Str("image", image)

	// Check if pod exists
	ctxChild, cancel := globals.GetGlobalTimeouts().Kubernetes().WithTimeout(ctx)
	defer cancel()
	pod, err := ib.Context.ACS().CurrentClusterCache().Pod().V1().Read().Get(ctxChild, podName, meta.GetOptions{})
	if err == nil {
		//  ArangoSchedulerPod found
		if k8sutil.IsPodFailed(pod, utils.StringList{shared.ServerContainerName}) {
			// Wait some time before deleting the pod
			if time.Now().After(pod.GetCreationTimestamp().Add(30 * time.Second)) {
				err := globals.GetGlobalTimeouts().Kubernetes().RunWithTimeout(ctx, func(ctxChild context.Context) error {
					return ib.Context.ACS().CurrentClusterCache().PodsModInterface().V1().Delete(ctxChild, podName, meta.DeleteOptions{})
				})
				if err != nil && !kerrors.IsNotFound(err) {
					log.Err(err).Warn("Failed to delete Image ID  ArangoSchedulerPod")
					return false, nil
				}
			}
			return false, nil
		}
		if !k8sutil.IsPodReady(pod) {
			log.Debug("Image ID  ArangoSchedulerPod is not yet ready")
			ib.deleteExpiredImageIDPod(ctx, log, pod)
			return true, nil
		}

		imageID, ok := k8sutil.GetArangoDBImageIDFromContainerStatuses(pod.Status.ContainerStatuses, shared.ServerContainerName)
		if !ok {
			// Fall back to specified image
			imageID = image
		}

		// Try fetching the ArangoDB version
		client, err := arangod.CreateArangodImageIDClient(ctx, ib.APIObject, pod.Status.PodIP, false)
		if err != nil {
			log.Err(err).Warn("Failed to create Image ID  ArangoSchedulerPod client")
			ib.deleteExpiredImageIDPod(ctx, log, pod)
			return true, nil
		}
		ctxChild, cancel = globals.GetGlobalTimeouts().ArangoD().WithTimeout(ctx)
		defer cancel()
		v, err := client.Version(ctxChild)
		if err != nil {
			log.Err(err).Debug("Failed to fetch version from Image ID  ArangoSchedulerPod")
			ib.deleteExpiredImageIDPod(ctx, log, pod)
			return true, nil
		}
		version := v.Version
		enterprise := goStrings.ToLower(v.License) == "enterprise"

		// We have all the info we need now, kill the pod and store the image info.
		err = globals.GetGlobalTimeouts().Kubernetes().RunWithTimeout(ctx, func(ctxChild context.Context) error {
			return ib.Context.ACS().CurrentClusterCache().PodsModInterface().V1().Delete(ctxChild, podName, meta.DeleteOptions{})
		})
		if err != nil && !kerrors.IsNotFound(err) {
			log.Err(err).Warn("Failed to delete Image ID  ArangoSchedulerPod")
			return true, nil
		}

		info := api.ImageInfo{
			Image:           image,
			ImageID:         imageID,
			ArangoDBVersion: version,
			Enterprise:      enterprise,
		}
		ib.Status.Images.AddOrUpdate(info)
		if err := ib.UpdateCRStatus(ib.Status); err != nil {
			log.Err(err).Warn("Failed to save Image Info in CR status")
			return true, errors.WithStack(err)
		}
		// We're done
		log.
			Str("image-id", imageID).
			Str("arangodb-version", string(version)).
			Debug("Found image ID and ArangoDB version")
		return false, nil
	}

	// Find license
	var license *string
	if s := ib.Spec.License; s.HasSecretName() {
		if secret, ok := cachedStatus.Secret().V1().GetSimple(s.GetSecretName()); ok {
			if _, ok := secret.Data[utilConstants.SecretKeyToken]; ok {
				license = util.NewType[string](s.GetSecretName())
			}
		}
	}

	imagePod := ImageUpdatePod{
		spec:      ib.Spec,
		status:    ib.Status,
		apiObject: ib.APIObject,
		containerCreator: &ArangoDIdentity{
			ContainerCreator: &ContainerIdentity{
				ID:              ib.Spec.ID,
				image:           image,
				imagePullPolicy: ib.Spec.GetImagePullPolicy(),
			},
			ID:        ib.Spec.ID,
			License:   license,
			ipAddress: ib.Spec.GetListenAddr(),
		},
	}
	imagePod.containerCreator.input = imagePod.AsInput()

	pod, err = resources.RenderArangoPod(ctx, cachedStatus, ib.APIObject, role, id, podName, &imagePod)
	if err != nil {
		log.Err(err).Debug("Failed to render image ID pod")
		return true, errors.WithStack(err)
	}

	// here we need a pod with selector
	err = globals.GetGlobalTimeouts().Kubernetes().RunWithTimeout(ctx, func(ctxChild context.Context) error {
		_, _, err := resources.CreateArangoPod(ctxChild, ib.Context.ACS().CurrentClusterCache().PodsModInterface().V1(), ib.APIObject, ib.Spec, api.ServerGroupImageDiscovery, pod)
		return err
	})
	if err != nil {
		log.Err(err).Debug("Failed to create image ID pod")
		return true, errors.WithStack(err)
	}
	// Come back soon to inspect the pod
	return true, nil
}

// deleteExpiredImageIDPod deletes the Image ID Pod which did not identify the image within imageIDPodMaxAge.
// The Pod is created again, from the current spec, in the next inspection.
func (ib *imagesBuilder) deleteExpiredImageIDPod(ctx context.Context, log logging.Logger, pod *core.Pod) {
	if k8sutil.IsPodMarkedForDeletion(pod) || time.Since(pod.GetCreationTimestamp().Time) < imageIDPodMaxAge {
		return
	}

	err := globals.GetGlobalTimeouts().Kubernetes().RunWithTimeout(ctx, func(ctxChild context.Context) error {
		return ib.Context.ACS().CurrentClusterCache().PodsModInterface().V1().Delete(ctxChild, pod.GetName(), meta.DeleteOptions{
			Preconditions: meta.NewUIDPreconditions(string(pod.GetUID())),
		})
	})
	if err != nil {
		if !kerrors.IsNotFound(err) {
			log.Err(err).Warn("Failed to delete expired Image ID Pod")
		}
		return
	}

	log.Dur("max-age", imageIDPodMaxAge).Info("Image has not been identified in time, recreating Image ID Pod")
}

func (i *ImageUpdatePod) Annotations() map[string]string {
	return nil
}

func (i *ImageUpdatePod) Labels() map[string]string {
	return nil
}

func (i *ImageUpdatePod) GetName() string {
	return i.apiObject.GetName()
}

func (i *ImageUpdatePod) GetRole() string {
	return "id"
}

func (i *ImageUpdatePod) Init(_ context.Context, _ interfaces.Inspector, pod *core.PodTemplateSpec) error {
	terminationGracePeriodSeconds := int64((time.Second * 30).Seconds())
	pod.Spec.TerminationGracePeriodSeconds = &terminationGracePeriodSeconds
	pod.Spec.PriorityClassName = i.spec.ID.Get().PriorityClassName

	return nil
}

func (i *ImageUpdatePod) GetImagePullSecrets() []string {
	return i.spec.ImagePullSecrets
}

func (i *ImageUpdatePod) GetContainerCreator() interfaces.ContainerCreator {
	return i.containerCreator
}

func (i *ImageUpdatePod) GetRestartPolicy() core.RestartPolicy {
	return core.RestartPolicyNever
}

func (i *ImageUpdatePod) GetAffinityRole() string {
	return ""
}

func (i *ImageUpdatePod) GetVolumes() []core.Volume {
	return getVolumes(i.AsInput()).Volumes()
}

func (i *ImageUpdatePod) GetSidecars(spec *core.PodTemplateSpec) error {
	return nil
}

func (i *ImageUpdatePod) GetInitContainers(cachedStatus interfaces.Inspector) ([]core.Container, error) {
	return nil, nil
}

func (i *ImageUpdatePod) GetFinalizers() []string {
	return nil
}

func (i *ImageUpdatePod) GetTolerations() []core.Toleration {
	shortDur := tolerations.TolerationDuration{
		Forever:  false,
		TimeSpan: time.Second * 5,
	}

	ts := make([]core.Toleration, 0, 3+len(i.spec.ID.Get().Tolerations))

	if idTolerations := i.spec.ID.Get().Tolerations; len(idTolerations) > 0 {
		for _, toleration := range idTolerations {
			ts = tolerations.AddTolerationIfNotFound(ts, toleration)
		}
	}

	ts = tolerations.AddTolerationIfNotFound(ts,
		tolerations.NewNoScheduleToleration(tolerations.TolerationArchitecture, tolerations.TolerationDuration{Forever: true}))
	ts = tolerations.AddTolerationIfNotFound(ts,
		tolerations.NewNoExecuteToleration(tolerations.TolerationKeyNodeNotReady, shortDur))
	ts = tolerations.AddTolerationIfNotFound(ts,
		tolerations.NewNoExecuteToleration(tolerations.TolerationKeyNodeUnreachable, shortDur))
	ts = tolerations.AddTolerationIfNotFound(ts,
		tolerations.NewNoExecuteToleration(tolerations.TolerationKeyNodeAlphaUnreachable, shortDur))

	return ts
}

func (i *ImageUpdatePod) IsDeploymentMode() bool {
	return true
}

func (i *ImageUpdatePod) GetNodeSelector() map[string]string {
	return i.spec.ID.Get().NodeSelector
}

func (i *ImageUpdatePod) GetServiceAccountName() string {
	return i.spec.ID.GetServiceAccountName()
}

func (i *ImageUpdatePod) GetPodAntiAffinity() *core.PodAntiAffinity {
	a := &core.PodAntiAffinity{}

	pod.AppendPodAntiAffinityDefault(i, a)

	a = kresources.MergePodAntiAffinity(a, i.spec.ID.Get().AntiAffinity)

	return kresources.OptionalPodAntiAffinity(a)
}

func (i *ImageUpdatePod) GetPodAffinity() *core.PodAffinity {
	a := &core.PodAffinity{}

	a = kresources.MergePodAffinity(a, i.spec.ID.Get().Affinity)

	return kresources.OptionalPodAffinity(a)
}

func (i *ImageUpdatePod) GetNodeAffinity() *core.NodeAffinity {
	a := &core.NodeAffinity{}
	pod.AppendArchSelector(a, i.spec.Architecture.AsNodeSelectorRequirement())

	a = kresources.MergeNodeAffinity(a, i.spec.ID.Get().NodeAffinity)

	return kresources.OptionalNodeAffinity(a)
}

func (i *ImageUpdatePod) Validate(_ interfaces.Inspector) error {
	return nil
}

func (i *ImageUpdatePod) ApplyPodSpec(p *core.PodSpec) error {
	if id := i.spec.ID; id != nil {
		p.SecurityContext = k8sutil.CreatePodSecurityContext(i.spec.ID.SecurityContext)
	}
	return nil
}

func (a *ContainerIdentity) GetCommand() ([]string, error) {
	return []string{a.GetExecutor()}, nil
}

// GetEnvs returns environment variables for identity containers.
func (a *ContainerIdentity) GetEnvs() ([]core.EnvVar, []core.EnvFromSource) {
	return nil, nil
}

func (a *ContainerIdentity) GetExecutor() string {
	return a.ID.GetEntrypoint(resources.ArangoDExecutor)
}

func (a *ContainerIdentity) GetImage() string {
	return a.image
}

func (a *ContainerIdentity) GetImagePullPolicy() core.PullPolicy {
	return a.imagePullPolicy
}

func (a *ContainerIdentity) GetLifecycle() (*core.Lifecycle, error) {
	return nil, nil
}

func (a *ContainerIdentity) GetName() string {
	return shared.ServerContainerName
}

func (a *ContainerIdentity) GetPorts() []core.ContainerPort {
	return []core.ContainerPort{
		{
			Name:          shared.ServerContainerName,
			ContainerPort: int32(shared.ArangoPort),
			Protocol:      core.ProtocolTCP,
		},
	}
}

func (a *ContainerIdentity) GetProbes() (*core.Probe, *core.Probe, *core.Probe, error) {
	return nil, nil, nil, nil
}

func (a *ContainerIdentity) GetResourceRequirements(scale float64) core.ResourceRequirements {
	return kresources.ScaleResources(kresources.ExtractPodAcceptedResourceRequirement(a.ID.GetResources()), scale)
}

func (a *ContainerIdentity) GetResourceRequirementsDefaultScale() float64 {
	return 1
}

func (a *ContainerIdentity) GetSecurityContext() *core.SecurityContext {
	return k8sutil.CreateSecurityContext(a.ID.Get().SecurityContext)
}

// GetVolumeMounts returns nil for the basic container identity.
func (a *ContainerIdentity) GetVolumeMounts() []core.VolumeMount {
	return nil
}

// GetCommand returns the command for the ArangoD container identification.
func (a *ArangoDIdentity) GetCommand() ([]string, error) {
	options := k8sutil.CreateOptionPairs(64)
	options.Add("--server.authentication", "false")
	options.Addf("--server.endpoint", "tcp://%s:%d", a.ipAddress, shared.ArangoPort)
	options.Add("--database.directory", shared.ArangodVolumeMountDir)
	options.Add("--log.output", "+")

	// Security
	options.Merge(pod.Security().Args(a.input))

	args := options.Copy().Sort().AsArgsWithCommand(a.GetExecutor())
	if added := a.ID.Get().Args; len(added) > 0 {
		args = append(args, added...)
	}

	return args, nil
}

// GetEnvs returns environment variables for Arango identity containers.
func (a *ArangoDIdentity) GetEnvs() ([]core.EnvVar, []core.EnvFromSource) {
	env := make([]core.EnvVar, 0)

	// Add advanced check for license
	if l := a.License; l != nil {
		env = append(env, k8sutil.CreateEnvSecretKeySelector(utilConstants.EnvArangoLicenseKey,
			*l, utilConstants.SecretKeyToken))
	}

	if len(env) > 0 {
		return env, nil
	}

	return nil, nil
}

// GetVolumeMounts returns volume mount for the ArangoD data.
func (a *ArangoDIdentity) GetVolumeMounts() []core.VolumeMount {
	return getVolumes(a.input).VolumeMounts()
}

func (a *ImageUpdatePod) AsInput() pod.Input {
	return pod.Input{
		ApiObject:  a.apiObject,
		Deployment: a.spec,
		Status:     a.status,
		Group:      api.ServerGroupImageDiscovery,
	}
}

func (i *ImageUpdatePod) Profiles() (schedulerApiv1beta1.ProfileTemplates, error) {
	return nil, nil
}

func getVolumes(input pod.Input) pod.Volumes {
	volumes := pod.NewVolumes()
	volumes.AddVolume(k8sutil.CreateVolumeEmptyDir(shared.ArangodVolumeName))
	volumes.AddVolumeMount(k8sutil.ArangodVolumeMount())

	// Security
	volumes.Append(pod.Security(), input)

	return volumes
}
