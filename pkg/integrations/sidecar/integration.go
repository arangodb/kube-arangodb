//
// DISCLAIMER
//
// Copyright 2023-2026 ArangoDB GmbH, Cologne, Germany

package sidecar

import (
	"fmt"
	goStrings "strings"

	core "k8s.io/api/core/v1"

	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	schedulerApiv1beta1 "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1"
	schedulerContainerApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1/container"
	schedulerContainerResourcesApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1/container/resources"
	schedulerIntegrationApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1/integration"
	schedulerPodApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1/pod"
	schedulerPodResourcesApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1beta1/pod/resources"
	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
	"github.com/arangodb/kube-arangodb/pkg/deployment/features"
	"github.com/arangodb/kube-arangodb/pkg/logging"
	"github.com/arangodb/kube-arangodb/pkg/util"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil"
)

const (
	ContainerName        = "integration"
	ListenPortName       = "integration"
	ListenPortHealthName = "health"
)

func NewResourceAppend(res core.ResourceRequirements) *schedulerApiv1beta1.ProfileTemplate {
	return &schedulerApiv1beta1.ProfileTemplate{
		Container: &schedulerApiv1beta1.ProfileContainerTemplate{
			Containers: map[string]schedulerContainerApi.Container{
				ContainerName: {
					Resources: &schedulerContainerResourcesApi.Resources{
						Resources: res.DeepCopy(),
					},
				},
			},
		},
	}
}

func NewShutdownAnnotations(coreContainers []string) *schedulerApiv1beta1.ProfileTemplate {
	pt := schedulerApiv1beta1.ProfileTemplate{
		Pod: &schedulerPodApi.Pod{
			Metadata: &schedulerPodResourcesApi.Metadata{
				Annotations: map[string]string{},
			},
		},
	}

	for _, container := range coreContainers {
		pt.Pod.Metadata.Annotations[fmt.Sprintf("%s/%s", utilConstants.AnnotationShutdownCoreContainer, container)] = utilConstants.AnnotationShutdownCoreContainerModeWait
	}

	return &pt
}

func NewIntegrationEnablement(integrations ...Integration) (*schedulerApiv1beta1.ProfileTemplate, error) {
	var envs, gEnvs []core.EnvVar
	var volumes []core.Volume
	var volumeMounts []core.VolumeMount
	var annotations = map[string]string{}

	for _, integration := range integrations {
		name := goStrings.Join(integration.Name(), "/")

		if err := integration.Validate(); err != nil {
			return nil, errors.Wrapf(err, "Failure in %s", name)
		}

		if lvolumes, lvolumeMounts, err := integration.Volumes(); err != nil {
			return nil, errors.Wrapf(err, "Failure in volumes %s", name)
		} else if len(lvolumes) > 0 || len(lvolumeMounts) > 0 {
			volumes = append(volumes, lvolumes...)
			volumeMounts = append(volumeMounts, lvolumeMounts...)
		}

		if anns, err := getIntegrationAnnotations(integration); err != nil {
			return nil, errors.Wrapf(err, "Failure in annotations %s", name)
		} else {
			for k, v := range anns {
				annotations[k] = v
			}
		}

		if lenvs, err := integration.Envs(); err != nil {
			return nil, errors.Wrapf(err, "Failure in envs %s", name)
		} else if len(lenvs) > 0 {
			envs = append(envs, lenvs...)
		}

		if lgenvs, err := integration.GlobalEnvs(); err != nil {
			return nil, errors.Wrapf(err, "Failure in global envs %s", name)
		} else if len(lgenvs) > 0 {
			gEnvs = append(gEnvs, lgenvs...)
		}
	}

	if len(envs) == 0 && len(gEnvs) == 0 {
		return nil, nil
	}

	return &schedulerApiv1beta1.ProfileTemplate{
		Priority: util.NewType(127),
		Pod: &schedulerPodApi.Pod{
			Metadata: &schedulerPodResourcesApi.Metadata{
				Annotations: annotations,
			},
			Volumes: &schedulerPodResourcesApi.Volumes{
				Volumes: volumes,
			},
		},
		Container: &schedulerApiv1beta1.ProfileContainerTemplate{
			Containers: map[string]schedulerContainerApi.Container{
				ContainerName: {
					Environments: &schedulerContainerResourcesApi.Environments{
						Env: envs,
					},
					VolumeMounts: &schedulerContainerResourcesApi.VolumeMounts{
						VolumeMounts: volumeMounts,
					},
				},
			},
			All: &schedulerContainerApi.Generic{
				Environments: &schedulerContainerResourcesApi.Environments{
					Env: gEnvs,
				},
			},
		},
	}, nil
}

// integrationContainer builds the integration sidecar container spec, merging the default template, the
// computed spec and any user override. When native is true it marks the container as a native sidecar
// (RestartPolicy=Always) as the final step, so the profile render routes it to the pod's init containers (and
// the marker survives a user-supplied Core).
func integrationContainer(image *schedulerContainerResourcesApi.Image, c, user *schedulerContainerApi.Container, native bool) schedulerContainerApi.Container {
	m := util.TypeOrDefault(k8sutil.CreateDefaultContainerTemplate(image).With(c).With(user))

	if native {
		if m.Core == nil {
			m.Core = &schedulerContainerResourcesApi.Core{}
		}
		m.Core.RestartPolicy = util.NewType(core.ContainerRestartPolicyAlways)
	}

	return m
}

func NewIntegration(name string, spec api.DeploymentSpec, status api.DeploymentStatus, image *schedulerContainerResourcesApi.Image, integration *schedulerIntegrationApi.Sidecar, native bool, profiles ...*schedulerApiv1beta1.ProfileTemplate) (*schedulerApiv1beta1.ProfileTemplate, error) {
	// Arguments

	exePath := k8sutil.BinaryPath()
	lifecycle, err := k8sutil.NewLifecycleFinalizersWithBinary(exePath)
	if err != nil {
		return nil, errors.Wrapf(err, "NewLifecycleFinalizers failed")
	}

	options := k8sutil.CreateOptionPairs(64)

	unixPath := fmt.Sprintf("%s/%s", utilConstants.SidecarUnixSocketMountPath, utilConstants.SidecarUnixSocketMountFile)
	unixHTTPPath := fmt.Sprintf("%s/%s", utilConstants.SidecarUnixSocketMountPath, utilConstants.SidecarUnixSocketMountHTTPFile)

	options.Addf("--services.address", "127.0.0.1:%d", integration.GetListenPort())
	options.Addf("--services.unix", "%s", unixPath)
	options.Addf("--services.gateway.unix", "%s", unixHTTPPath)
	options.Addf("--health.address", "0.0.0.0:%d", integration.GetControllerListenPort())
	options.Addf("--services.gateway.address", "127.0.0.1:%d", integration.GetHTTPListenPort())
	options.Add("--database.endpoint", k8sutil.ExtendDeploymentClusterDomain(fmt.Sprintf("%s-%s", name, spec.GetMode().ServingGroup().AsRole()), spec.ClusterDomain))
	options.Addf("--database.port", "%d", shared.ArangoPort)
	options.Add("--database.proto", util.BoolSwitch(spec.IsSecure(), "https", "http"))
	if spec.IsAuthenticated() {
		// Sign the ArangoDB client token locally from the mounted cluster JWT secret (the pre-central
		// "old mode") instead of minting it via the central authorization CreateToken RPC.
		options.Add("--database.auth", shared.ClusterJWTSecretVolumeMountDir)
	}
	options.Add("--services.gateway.enabled", true)

	// When the pass-sidecar-debug-options feature is enabled, propagate the operator's own --log.level to the
	// injected sidecar, so a single operator-level setting (e.g. --log.level=debug, or --log.level=grpc-service=debug
	// for just the sidecar->central proxy trace) turns on debug logging here too. Off by default - the sidecar
	// follows its own default level, matching the internal authorization sidecar (internal_sidecar.go).
	if features.PassSidecarDebugOptions().Enabled() {
		for _, lvl := range logging.ConfiguredLevels() {
			options.Add("--log.level", lvl)
		}
	}

	// Envs

	var envs = []core.EnvVar{
		{
			Name:  utilConstants.INTEGRATION_API_ADDRESS.String(),
			Value: fmt.Sprintf("127.0.0.1:%d", integration.GetListenPort()),
		},
		{
			Name:  utilConstants.INTEGRATION_API_UNIX.String(),
			Value: unixPath,
		},
		{
			Name:  utilConstants.INTEGRATION_SERVICE_ADDRESS.String(),
			Value: fmt.Sprintf("127.0.0.1:%d", integration.GetListenPort()),
		},
		{
			Name:  utilConstants.INTEGRATION_HTTP_ADDRESS.String(),
			Value: fmt.Sprintf("127.0.0.1:%d", integration.GetHTTPListenPort()),
		},
		{
			Name:  utilConstants.INTEGRATION_HTTP_UNIX.String(),
			Value: unixHTTPPath,
		},
		{
			Name:  utilConstants.INTEGRATION_HTTP_ADDRESS_FULL.String(),
			Value: fmt.Sprintf("http://127.0.0.1:%d", integration.GetHTTPListenPort()),
		},
	}

	// Expose the deployment authentication/authorization modes to every container covered by the
	// integration sidecar profile.
	envs = append(envs, securityModeEnvs(spec, status)...)

	// INTEGRATION_ARANGO_JWT_FOLDER (the cluster JWT used to sign the integration's client connection to
	// the central service) is set by the authentication v1 integration profile, co-located with the
	// volume it depends on - not here on the shared integration container. Setting it here applied it to
	// every integration even when the authentication integration (and its mounted cluster JWT) is absent
	// (e.g. when the deployment is served by the central service), pointing it at an unmounted path and
	// failing every proxied call with Unauthenticated.

	c := schedulerContainerApi.Container{
		Core: &schedulerContainerResourcesApi.Core{
			Command: append([]string{exePath, "integration"}, options.Sort().AsArgs()...),
		},
		Environments: &schedulerContainerResourcesApi.Environments{
			Env: append(k8sutil.GetLifecycleEnv(), envs...),
		},
		Networking: &schedulerContainerResourcesApi.Networking{
			Ports: []core.ContainerPort{
				{
					Name:          ListenPortName,
					ContainerPort: int32(integration.GetListenPort()),
					Protocol:      core.ProtocolTCP,
				},
				{
					Name:          ListenPortHealthName,
					ContainerPort: int32(integration.GetControllerListenPort()),
					Protocol:      core.ProtocolTCP,
				},
			},
		},
		Image: image,

		Lifecycle: &schedulerContainerResourcesApi.Lifecycle{
			Lifecycle: lifecycle,
		},

		Probes: &schedulerContainerResourcesApi.Probes{
			ReadinessProbe: &core.Probe{
				ProbeHandler: core.ProbeHandler{
					GRPC: &core.GRPCAction{
						Port: int32(integration.GetControllerListenPort()),
					},
				},
				InitialDelaySeconds: 1,  // Wait 1s before first probe
				TimeoutSeconds:      2,  // Timeout of each probe is 2s
				PeriodSeconds:       30, // Interval between probes is 30s
				SuccessThreshold:    1,  // Single probe is enough to indicate success
				FailureThreshold:    2,  // Need 2 failed probes to consider a failed state
			},
		},

		VolumeMounts: &schedulerContainerResourcesApi.VolumeMounts{
			VolumeMounts: []core.VolumeMount{
				{
					Name:      utilConstants.SidecarUnixSocketMountName,
					MountPath: utilConstants.SidecarUnixSocketMountPath,
				},
			},
		},
	}

	pt := schedulerApiv1beta1.ProfileTemplate{
		Priority: util.NewType(128),
		Container: &schedulerApiv1beta1.ProfileContainerTemplate{
			All: &schedulerContainerApi.Generic{
				Environments: &schedulerContainerResourcesApi.Environments{
					Env: envs,
				},
				VolumeMounts: &schedulerContainerResourcesApi.VolumeMounts{
					VolumeMounts: []core.VolumeMount{
						{
							Name:      utilConstants.SidecarUnixSocketMountName,
							MountPath: utilConstants.SidecarUnixSocketMountPath,
							ReadOnly:  true,
						},
					},
				},
			},
			Containers: map[string]schedulerContainerApi.Container{
				ContainerName: integrationContainer(image, &c, integration.GetContainer(), native),
			},
		},
		Pod: &schedulerPodApi.Pod{
			Metadata: &schedulerPodResourcesApi.Metadata{
				Annotations: map[string]string{},
			},
			Volumes: &schedulerPodResourcesApi.Volumes{
				Volumes: []core.Volume{
					{
						Name: utilConstants.SidecarUnixSocketMountName,
						VolumeSource: core.VolumeSource{
							EmptyDir: &core.EmptyDirVolumeSource{},
						},
					},
				},
			},
		},
	}

	pt.Container.All.Environments = &schedulerContainerResourcesApi.Environments{
		Env: envs,
	}

	res := &pt

	for _, prof := range profiles {
		res = res.With(prof)
	}

	return res, nil
}

// securityModeEnvs returns env vars describing the deployment's authentication and authorization
// modes. INTEGRATION_AUTHORIZATION_MODE_COREDB reports RBAC only when the rbac-coredb feature enables
// core-level enforcement (arangod --server.external-rbac-service); otherwise the ArangoDB core does not
// enforce RBAC (it is applied by the platform gateway) and it reports None or Native.
func securityModeEnvs(spec api.DeploymentSpec, status api.DeploymentStatus) []core.EnvVar {
	authentication := "None"
	if spec.Gateway != nil && spec.Gateway.Authentication != nil {
		authentication = "SSO"
	} else if spec.Authentication.IsAuthenticated() {
		authentication = "Native"
	}

	authorization := "None"
	if status.Conditions.IsTrue(api.ConditionTypeGatewaySidecarEnabled) {
		authorization = "RBAC"
	} else if spec.Authentication.IsAuthenticated() {
		authorization = "Native"
	}

	authorizationCoreDB := authorization
	if authorizationCoreDB == "RBAC" && !features.RBACCoreDB().Enabled() {
		authorizationCoreDB = "Native"
	}

	return []core.EnvVar{
		{Name: "INTEGRATION_AUTHENTICATION_MODE", Value: authentication},
		{Name: "INTEGRATION_AUTHORIZATION_MODE", Value: authorization},
		{Name: "INTEGRATION_AUTHORIZATION_MODE_COREDB", Value: authorizationCoreDB},
	}
}
