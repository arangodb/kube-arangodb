//
// DISCLAIMER
//
// Copyright 2024-2026 ArangoDB GmbH, Cologne, Germany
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
	"time"

	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	platformApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1"
	schedulerApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1"
	schedulerApiv1beta1 "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1"
	schedulerContainerApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1/container"
	schedulerContainerResourcesApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1/container/resources"
	schedulerPodApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1/pod"
	schedulerPodResourcesApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1/pod/resources"
	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
	"github.com/arangodb/kube-arangodb/pkg/deployment/patch"
	"github.com/arangodb/kube-arangodb/pkg/deployment/pod"
	integrationsSidecar "github.com/arangodb/kube-arangodb/pkg/integrations/sidecar"
	"github.com/arangodb/kube-arangodb/pkg/metrics"
	"github.com/arangodb/kube-arangodb/pkg/scheduler"
	"github.com/arangodb/kube-arangodb/pkg/util"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil"
	inspectorInterface "github.com/arangodb/kube-arangodb/pkg/util/k8sutil/inspector"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/kerrors"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/patcher"
)

var (
	divisor1m  = resource.MustParse("1m")
	divisor1Mi = resource.MustParse("1Mi")
)

var (
	inspectedArangoProfilesCounters     = metrics.MustRegisterCounterVec(metricsComponent, "inspected_arango_profiles", "Number of ArangoProfiles inspections per deployment", metrics.DeploymentName)
	inspectArangoProfilesDurationGauges = metrics.MustRegisterGaugeVec(metricsComponent, "inspect_arango_profiles_duration", "Amount of time taken by a single inspection of all ArangoProfiles for a deployment (in sec)", metrics.DeploymentName)
)

func matchArangoProfilesLabels(labels map[string]string, additional ...util.KV[string, string]) *schedulerApi.ProfileSelectors {
	if labels == nil {
		return nil
	}

	out := make(map[string]string)

	for k, v := range labels {
		out[k] = v
	}

	for _, k := range additional {
		out[k.K] = k.V
	}

	return &schedulerApi.ProfileSelectors{
		Label: &meta.LabelSelector{
			MatchLabels: out,
		},
	}
}

// EnsureArangoProfiles creates all ArangoProfiles needed to run the given deployment
func (r *Resources) EnsureArangoProfiles(ctx context.Context, cachedStatus inspectorInterface.Inspector) error {
	start := time.Now()
	spec := r.context.GetSpec()
	status := r.context.GetStatus()
	apiObject := r.context.GetAPIObject()
	deploymentName := apiObject.GetName()

	defer metrics.SetDuration(inspectArangoProfilesDurationGauges.WithLabelValues(deploymentName), start)
	counterMetric := inspectedArangoProfilesCounters.WithLabelValues(deploymentName)

	reconcileRequired := k8sutil.NewReconcile(cachedStatus)

	gen := func(name, version string, generator func() (integrationsSidecar.Integration, bool)) func() (string, *schedulerApi.ArangoProfile, error) {
		return func() (string, *schedulerApi.ArangoProfile, error) {
			counterMetric.Inc()
			fullName := fmt.Sprintf("%s-int-%s-%s", deploymentName, name, version)

			intgr, exists := generator()
			if !exists {
				return fullName, nil, nil
			}

			integration, err := integrationsSidecar.NewIntegrationEnablement(intgr)
			if err != nil {
				return "", nil, err
			}

			template, err := scheduler.ProfileTemplateToV1(integration)
			if err != nil {
				return "", nil, err
			}

			key, v := utilConstants.NewProfileIntegration(name, version)

			return fullName, &schedulerApi.ArangoProfile{
				ObjectMeta: meta.ObjectMeta{
					Name:      fullName,
					Namespace: apiObject.GetNamespace(),
					OwnerReferences: []meta.OwnerReference{
						apiObject.AsOwner(),
					},
				},
				Spec: schedulerApi.ProfileSpec{
					Selectors: matchArangoProfilesLabels(map[string]string{
						utilConstants.ProfilesDeployment: deploymentName,
						key:                              v,
					}),
					Template: template,
				},
			}, nil
		}
	}

	genf := func(name, version, feature string, generator func() (integrationsSidecar.Integration, bool)) func() (string, *schedulerApi.ArangoProfile, error) {
		return func() (string, *schedulerApi.ArangoProfile, error) {
			counterMetric.Inc()
			fullName := fmt.Sprintf("%s-int-%s-%s-%s", deploymentName, name, version, feature)

			intgr, exists := generator()
			if !exists {
				return fullName, nil, nil
			}

			integration, err := integrationsSidecar.NewIntegrationEnablement(intgr)
			if err != nil {
				return "", nil, err
			}

			template, err := scheduler.ProfileTemplateToV1(integration)
			if err != nil {
				return "", nil, err
			}

			key, v := utilConstants.NewProfileIntegration(name, version)

			return fullName, &schedulerApi.ArangoProfile{
				ObjectMeta: meta.ObjectMeta{
					Name:      fullName,
					Namespace: apiObject.GetNamespace(),
					OwnerReferences: []meta.OwnerReference{
						apiObject.AsOwner(),
					},
				},
				Spec: schedulerApi.ProfileSpec{
					Selectors: matchArangoProfilesLabels(map[string]string{
						utilConstants.ProfilesDeployment: deploymentName,
						key:                              v,
					}, util.KV[string, string]{
						K: utilConstants.NewProfileIntegrationFeature(name, feature),
						V: utilConstants.ProfilesExtensionEnabled,
					}),
					Template: template,
				},
			}, nil
		}
	}

	always := func(in integrationsSidecar.Integration) func() (integrationsSidecar.Integration, bool) {
		return func() (integrationsSidecar.Integration, bool) {
			return in, true
		}
	}

	never := func() (integrationsSidecar.Integration, bool) {
		return nil, false
	}

	// central drops the per-deployment (local) integration when the deployment is actually served by the
	// central integration service, i.e. when the GatewaySidecarEnabled condition is set. It must key on the
	// SAME condition as templateCentralServiceEnvs (which injects CENTRAL_INTEGRATION_SERVICE_ADDRESS): if it
	// keyed on features.CentralServices().Enabled() instead, the two could disagree - e.g. on a version where
	// the gateway sidecar is not supported, or during the window before the condition settles - leaving the
	// integration neither served locally nor routed centrally (observed as "unknown service ...").
	central := func(in func() (integrationsSidecar.Integration, bool)) func() (integrationsSidecar.Integration, bool) {
		if status.Conditions.IsTrue(api.ConditionTypeGatewaySidecarEnabled) {
			return never
		}
		return in
	}

	// nonNativeSidecars drops the integration when native sidecars are active: with native sidecars the kubelet
	// manages the sidecar lifecycle (ordered shutdown around the main container), so the custom shutdown handler
	// is redundant and its profile/annotations must not be rendered. It keys on the SAME decision as the pod
	// builder's native-sidecar move (feature enabled AND the discovered cluster Kubernetes version supported),
	// so the two never disagree.
	nonNativeSidecars := func(in func() (integrationsSidecar.Integration, bool)) func() (integrationsSidecar.Integration, bool) {
		if nativeSidecarsActive(cachedStatus) {
			return never
		}
		return in
	}

	if changed, ready, err := r.ensureArangoProfilesFactory(ctx, cachedStatus,
		func() (string, *schedulerApi.ArangoProfile, error) {
			counterMetric.Inc()
			name := fmt.Sprintf("%s-int", deploymentName)

			integration, err := integrationsSidecar.NewIntegration(
				r.context.GetName(),
				r.context.GetSpec(),
				status,
				&schedulerContainerResourcesApi.Image{
					Image: util.NewType(r.context.GetOperatorImage()),
				}, spec.Integration.GetSidecar(), nativeSidecarsActive(cachedStatus),
				r.arangoDeploymentProfileTemplate(cachedStatus),
				r.arangoDeploymentCATemplate(),
				r.templateKubernetesEnvs(),
				r.templateResourceEnvs(),
				r.templateImagePullSecrets(),
				r.templateCentralServiceEnvs(deploymentName, spec, status, cachedStatus),
			)
			if err != nil {
				return "", nil, err
			}

			template, err := scheduler.ProfileTemplateToV1(integration)
			if err != nil {
				return "", nil, err
			}

			return name, &schedulerApi.ArangoProfile{
				ObjectMeta: meta.ObjectMeta{
					Name:      name,
					Namespace: apiObject.GetNamespace(),
					OwnerReferences: []meta.OwnerReference{
						apiObject.AsOwner(),
					},
				},
				Spec: schedulerApi.ProfileSpec{
					Selectors: matchArangoProfilesLabels(map[string]string{
						utilConstants.ProfilesDeployment: deploymentName,
					}),
					Template: template,
				},
			}, nil
		},
		gen(utilConstants.ProfilesIntegrationAuthz, utilConstants.ProfilesIntegrationV0, always(integrationsSidecar.IntegrationAuthorizationV0{})),
		gen(utilConstants.ProfilesIntegrationAuthz, utilConstants.ProfilesIntegrationV1, always(integrationsSidecar.IntegrationAuthorizationV1{Status: status})),
		gen(utilConstants.ProfilesIntegrationAuthn, utilConstants.ProfilesIntegrationV1, central(always(integrationsSidecar.IntegrationAuthenticationV1{Spec: spec, DeploymentName: apiObject.GetName()}))),
		gen(utilConstants.ProfilesIntegrationSched, utilConstants.ProfilesIntegrationV1, always(integrationsSidecar.IntegrationSchedulerV1{})),
		gen(utilConstants.ProfilesIntegrationSched, utilConstants.ProfilesIntegrationV2, always(integrationsSidecar.IntegrationSchedulerV2{
			Spec:           spec,
			DeploymentName: apiObject.GetName(),
		})),
		gen(utilConstants.ProfilesIntegrationShutdown, utilConstants.ProfilesIntegrationV1, nonNativeSidecars(always(integrationsSidecar.IntegrationShutdownV1{}))),
		// The debug-output integration keeps the existing shutdown:debug profile label (backward compatible):
		// an existing pod carrying it keeps uploading its /debug volume on shutdown, now via the standalone
		// debug-output integration (SIGTERM), so it works regardless of native sidecars.
		genf(utilConstants.ProfilesIntegrationShutdown, utilConstants.ProfilesIntegrationV1, "debug", always(integrationsSidecar.IntegrationDebugOutputV1{})),
		gen(utilConstants.ProfilesIntegrationEnvoy, utilConstants.ProfilesIntegrationV3, always(integrationsSidecar.IntegrationEnvoyV3{Spec: spec})),
		gen(utilConstants.ProfilesIntegrationStorage, utilConstants.ProfilesIntegrationV1, func() (integrationsSidecar.Integration, bool) {
			if v, err := cachedStatus.ArangoPlatformStorage().V1(); err == nil {
				if p, ok := v.GetSimple(deploymentName); ok {
					if p.Status.Conditions.IsTrue(platformApi.ReadyCondition) {
						return integrationsSidecar.IntegrationStorageV1{
							PlatformStorage: p,
						}, true
					}
				}
			}

			return nil, false
		}),
		gen(utilConstants.ProfilesIntegrationMeta, utilConstants.ProfilesIntegrationV1, central(always(integrationsSidecar.IntegrationMetaV1{KeysSecret: metaKeysSecret(deploymentName, status, cachedStatus)}))),
		gen(utilConstants.ProfilesIntegrationEvents, utilConstants.ProfilesIntegrationV1, always(integrationsSidecar.IntegrationEventsV1{})),
		gen(utilConstants.ProfilesIntegrationLink, utilConstants.ProfilesIntegrationV1, always(integrationsSidecar.NewIntegrationLinkV1(spec, status.Conditions.IsTrue(api.ConditionTypeGatewaySidecarEnabled)))),
		gen(utilConstants.ProfilesIntegrationStorage, utilConstants.ProfilesIntegrationV2, central(func() (integrationsSidecar.Integration, bool) {
			if v, err := cachedStatus.ArangoPlatformStorage().V1(); err == nil {
				if p, ok := v.GetSimple(deploymentName); ok {
					if p.Status.Conditions.IsTrue(platformApi.ReadyCondition) {
						return integrationsSidecar.IntegrationStorageV2{
							Storage: p,
							EnvAuth: storageS3EnvAuth(cachedStatus, p),
						}, true
					}
				}
			}

			return nil, false
		}))); err != nil {
		return err
	} else if changed {
		reconcileRequired.Required()
	} else {
		if ready != status.Conditions.IsTrue(api.ConditionTypeProfilesReady) {
			if err = r.context.WithStatusUpdate(ctx, func(s *api.DeploymentStatus) bool {
				if ready {
					return s.Conditions.Update(api.ConditionTypeProfilesReady, true, "Profiles ready", "Profiles  Ready")
				} else {
					return s.Conditions.Update(api.ConditionTypeProfilesReady, false, "Profiles not ready", "Profiles not Ready")
				}
			}); err != nil {
				return err
			}

			r.log.Info("Updated profiles ready")

			reconcileRequired.Required()
		}
	}

	return reconcileRequired.Reconcile(ctx)
}

func (r *Resources) arangoDeploymentInternalAddress(cachedStatus inspectorInterface.Inspector) string {
	spec := r.context.GetSpec()
	apiObject := r.context.GetAPIObject()
	deploymentName := apiObject.GetName()

	proto := util.BoolSwitch(spec.IsSecure(), "https", "http")
	svc, ok := cachedStatus.Service().V1().GetSimple(deploymentName)
	if !ok {
		return ""
	}

	if spec.CommunicationMethod.Get() == api.DeploymentCommunicationMethodIP {
		if ip := svc.Spec.ClusterIP; ip != core.ClusterIPNone && ip != "" {
			return fmt.Sprintf("%s://%s:%d", proto, ip, shared.ArangoPort)
		}
	}

	return fmt.Sprintf("%s://%s:%d", proto, k8sutil.CreateDatabaseClientServiceDNSNameWithDomain(svc, spec.ClusterDomain), shared.ArangoPort)
}

func (r *Resources) arangoDeploymentProfileTemplate(cachedStatus inspectorInterface.Inspector) *schedulerApiv1beta1.ProfileTemplate {
	apiObject := r.context.GetAPIObject()
	deploymentName := apiObject.GetName()

	var envs []core.EnvVar

	envs = append(envs,
		core.EnvVar{
			Name:  utilConstants.ARANGO_DEPLOYMENT_NAME.String(),
			Value: deploymentName,
		},
		core.EnvVar{
			Name:  utilConstants.ARANGO_DEPLOYMENT_ENDPOINT.String(),
			Value: r.arangoDeploymentInternalAddress(cachedStatus),
		},
		core.EnvVar{
			Name:  utilConstants.ARANGODB_ENDPOINT.String(),
			Value: r.arangoDeploymentInternalAddress(cachedStatus),
		},
	)

	if !r.context.GetSpec().IsAuthenticated() {
		envs = append(envs, core.EnvVar{
			Name:  utilConstants.AUTHENTICATION_ENABLED.String(),
			Value: r.arangoDeploymentInternalAddress(cachedStatus),
		})
	}

	return &schedulerApiv1beta1.ProfileTemplate{
		Container: &schedulerApiv1beta1.ProfileContainerTemplate{
			All: &schedulerContainerApi.Generic{
				Environments: &schedulerContainerResourcesApi.Environments{
					Env: envs,
				},
			},
		},
	}
}

func (r *Resources) templateKubernetesEnvs() *schedulerApiv1beta1.ProfileTemplate {
	return &schedulerApiv1beta1.ProfileTemplate{
		Container: &schedulerApiv1beta1.ProfileContainerTemplate{
			All: &schedulerContainerApi.Generic{
				Environments: &schedulerContainerResourcesApi.Environments{
					Env: []core.EnvVar{
						{
							Name: utilConstants.KUBERNETES_NAMESPACE.String(),
							ValueFrom: &core.EnvVarSource{
								FieldRef: &core.ObjectFieldSelector{
									FieldPath: "metadata.namespace",
								},
							},
						},
						{
							Name: utilConstants.KUBERNETES_POD_NAME.String(),
							ValueFrom: &core.EnvVarSource{
								FieldRef: &core.ObjectFieldSelector{
									FieldPath: "metadata.name",
								},
							},
						},
						{
							Name: utilConstants.KUBERNETES_POD_IP.String(),
							ValueFrom: &core.EnvVarSource{
								FieldRef: &core.ObjectFieldSelector{
									FieldPath: "status.podIP",
								},
							},
						},
						{
							Name: utilConstants.KUBERNETES_SERVICE_ACCOUNT.String(),
							ValueFrom: &core.EnvVarSource{
								FieldRef: &core.ObjectFieldSelector{
									FieldPath: "spec.serviceAccountName",
								},
							},
						},
					},
				},
			},
		},
	}
}

func (r *Resources) templateImagePullSecrets() *schedulerApiv1beta1.ProfileTemplate {
	if _, ok := r.context.ACS().CurrentClusterCache().Secret().V1().GetSimple(pod.GetLicenseRegistryCredentialsSecretName(r.name)); ok {
		return &schedulerApiv1beta1.ProfileTemplate{
			Pod: &schedulerPodApi.Pod{
				Image: &schedulerPodResourcesApi.Image{
					ImagePullSecrets: []string{
						pod.GetLicenseRegistryCredentialsSecretName(r.name),
					},
				},
			},
		}
	}

	return &schedulerApiv1beta1.ProfileTemplate{}
}

func (r *Resources) templateResourceEnvs() *schedulerApiv1beta1.ProfileTemplate {
	return &schedulerApiv1beta1.ProfileTemplate{
		Container: &schedulerApiv1beta1.ProfileContainerTemplate{
			All: &schedulerContainerApi.Generic{
				Environments: &schedulerContainerResourcesApi.Environments{
					Env: []core.EnvVar{

						{
							Name: utilConstants.CONTAINER_CPU_REQUESTS.String(),
							ValueFrom: &core.EnvVarSource{
								ResourceFieldRef: &core.ResourceFieldSelector{
									Resource: "requests.cpu",
									Divisor:  divisor1m,
								},
							},
						},
						{
							Name: utilConstants.CONTAINER_MEMORY_REQUESTS.String(),
							ValueFrom: &core.EnvVarSource{
								ResourceFieldRef: &core.ResourceFieldSelector{
									Resource: "requests.memory",
									Divisor:  divisor1Mi,
								},
							},
						},
						{
							Name: utilConstants.CONTAINER_CPU_LIMITS.String(),
							ValueFrom: &core.EnvVarSource{
								ResourceFieldRef: &core.ResourceFieldSelector{
									Resource: "limits.cpu",
									Divisor:  divisor1m,
								},
							},
						},
						{
							Name: utilConstants.CONTAINER_MEMORY_LIMITS.String(),
							ValueFrom: &core.EnvVarSource{
								ResourceFieldRef: &core.ResourceFieldSelector{
									Resource: "limits.memory",
									Divisor:  divisor1Mi,
								},
							},
						},
					},
				},
			},
		},
	}
}

func (r *Resources) templateCentralServiceEnvs(name string, spec api.DeploymentSpec, status api.DeploymentStatus, cachedStatus inspectorInterface.Inspector) *schedulerApiv1beta1.ProfileTemplate {
	if !status.Conditions.IsTrue(api.ConditionTypeGatewaySidecarEnabled) {
		return nil
	}

	svc, ok := cachedStatus.Service().V1().GetSimple(k8sutil.CreateSidecarClientServiceName(name))
	if !ok {
		return nil
	}

	v := svc.GetName()

	if spec.CommunicationMethod.Type() == api.DeploymentCommunicationMethodTypeIP {
		v = svc.Spec.ClusterIP
	}

	return &schedulerApiv1beta1.ProfileTemplate{
		Container: &schedulerApiv1beta1.ProfileContainerTemplate{
			All: &schedulerContainerApi.Generic{
				Environments: &schedulerContainerResourcesApi.Environments{
					Env: []core.EnvVar{
						{
							Name:  utilConstants.CENTRAL_INTEGRATION_SERVICE_ADDRESS.String(),
							Value: fmt.Sprintf("%s:%d", v, shared.InternalSidecarContainerPortGRPC),
						},
						{
							Name:  utilConstants.CENTRAL_INTEGRATION_HTTP_ADDRESS.String(),
							Value: fmt.Sprintf("%s:%d", v, shared.InternalSidecarContainerPortHTTP),
						},
						{
							Name:  utilConstants.CENTRAL_INTEGRATION_HTTP_ADDRESS_FULL.String(),
							Value: fmt.Sprintf("%s://%s:%d", util.BoolSwitch(spec.IsSecure(), "https", "http"), v, shared.InternalSidecarContainerPortHTTP),
						},
						{
							Name:  utilConstants.CENTRAL_INTEGRATION_SECURED.String(),
							Value: util.BoolSwitch(spec.IsSecure(), "true", "false"),
						},
					},
				},
			},
		},
	}
}

func (r *Resources) arangoDeploymentCATemplate() *schedulerApiv1beta1.ProfileTemplate {
	t := r.context.GetSpec().TLS
	if !t.IsSecure() {
		return nil
	}

	return &schedulerApiv1beta1.ProfileTemplate{
		Pod: &schedulerPodApi.Pod{
			Volumes: &schedulerPodResourcesApi.Volumes{
				Volumes: []core.Volume{
					{
						Name: "deployment-int-ca",
						VolumeSource: core.VolumeSource{
							Secret: &core.SecretVolumeSource{
								SecretName: GetCASecretName(r.context.GetAPIObject()),
							},
						},
					},
				},
			},
		},
		Container: &schedulerApiv1beta1.ProfileContainerTemplate{
			All: &schedulerContainerApi.Generic{
				Environments: &schedulerContainerResourcesApi.Environments{
					Env: []core.EnvVar{
						{
							Name:  utilConstants.ARANGO_DEPLOYMENT_CA.String(),
							Value: fmt.Sprintf("/etc/deployment-int/ca/%s", CACertName),
						},
					},
				},
				VolumeMounts: &schedulerContainerResourcesApi.VolumeMounts{
					VolumeMounts: []core.VolumeMount{
						{
							Name:              "deployment-int-ca",
							ReadOnly:          true,
							RecursiveReadOnly: nil,
							MountPath:         "/etc/deployment-int/ca",
						},
					},
				},
			},
		},
	}
}

func (r *Resources) ensureArangoProfilesFactory(ctx context.Context, cachedStatus inspectorInterface.Inspector, expected ...func() (string, *schedulerApi.ArangoProfile, error)) (bool, bool, error) {
	var changed bool
	var ready = true

	for _, e := range expected {
		name, profile, err := e()
		if err != nil {
			return false, false, err
		}
		if c, rdy, err := r.ensureArangoProfile(ctx, cachedStatus, name, profile); err != nil {
			return false, false, err
		} else {
			if c {
				changed = true
			}

			if !rdy {
				ready = false
			}
		}
	}

	return changed, ready, nil
}

func (r *Resources) ensureArangoProfile(ctx context.Context, cachedStatus inspectorInterface.Inspector, name string, expected *schedulerApi.ArangoProfile) (bool, bool, error) {
	arangoProfiles := cachedStatus.ArangoProfileModInterface().V1()

	if expected != nil && expected.GetName() != name {
		return false, false, errors.Errorf("Name mismatch")
	}

	if c, err := cachedStatus.ArangoProfile().V1(); err == nil {
		if s, ok := c.GetSimple(name); !ok {
			if expected != nil {
				if _, err := arangoProfiles.Create(ctx, expected, meta.CreateOptions{}); err != nil {
					return false, false, err
				}

				return true, false, nil
			}

			return false, true, nil
		} else {
			if expected == nil {
				if err := arangoProfiles.Delete(ctx, s.GetName(), meta.DeleteOptions{}); err != nil {
					if !kerrors.IsNotFound(err) {
						return false, false, err
					}
				}

				return true, false, nil
			}
			expectedChecksum, err := expected.Spec.Template.Checksum()
			if err != nil {
				return false, false, err
			}

			currChecksum, err := s.Spec.Template.Checksum()
			if err != nil {
				return false, false, err
			}

			if expected.Spec.Selectors == nil && s.Spec.Selectors != nil {
				// Remove
				if _, changed, err := patcher.Patcher[*schedulerApi.ArangoProfile](ctx, arangoProfiles, s, meta.PatchOptions{},
					func(in *schedulerApi.ArangoProfile) []patch.Item {
						return []patch.Item{
							patch.ItemRemove(patch.NewPath("spec", "selectors")),
						}
					}); err != nil {
					return false, false, err
				} else if changed {
					return true, false, nil
				}
			} else if !equality.Semantic.DeepEqual(expected.Spec.Selectors, s.Spec.Selectors) {
				if _, changed, err := patcher.Patcher[*schedulerApi.ArangoProfile](ctx, arangoProfiles, s, meta.PatchOptions{},
					func(in *schedulerApi.ArangoProfile) []patch.Item {
						return []patch.Item{
							patch.ItemReplace(patch.NewPath("spec", "selectors"), expected.Spec.Selectors),
						}
					}); err != nil {
					return false, false, err
				} else if changed {
					return true, false, nil
				}
			}

			if currChecksum != expectedChecksum {
				if _, changed, err := patcher.Patcher[*schedulerApi.ArangoProfile](ctx, arangoProfiles, s, meta.PatchOptions{},
					func(in *schedulerApi.ArangoProfile) []patch.Item {
						return []patch.Item{
							patch.ItemReplace(patch.NewPath("spec", "template"), util.TypeOrDefault(expected.Spec.Template)),
						}
					}); err != nil {
					return false, false, err
				} else if changed {
					return true, false, nil
				}
			}

			return false, s.Status.Conditions.IsTrue(schedulerApi.ReadyCondition), nil
		}
	}

	// Permission denied, nothing to do
	return false, true, nil
}
