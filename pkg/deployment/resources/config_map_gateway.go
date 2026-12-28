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
	"path"
	"path/filepath"
	"sort"

	"google.golang.org/protobuf/encoding/protojson"
	core "k8s.io/api/core/v1"
	kerrors "k8s.io/apimachinery/pkg/api/errors"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"

	pbImplEnvoyAuthV3Shared "github.com/arangodb/kube-arangodb/integrations/envoy/auth/v3/shared"
	pbInventoryV1 "github.com/arangodb/kube-arangodb/integrations/inventory/v1/definition"
	api "github.com/arangodb/kube-arangodb/pkg/apis/deployment/v1"
	networkingApi "github.com/arangodb/kube-arangodb/pkg/apis/networking/v1"
	platformApi "github.com/arangodb/kube-arangodb/pkg/apis/platform/v1"
	schedulerApi "github.com/arangodb/kube-arangodb/pkg/apis/scheduler/v1"
	shared "github.com/arangodb/kube-arangodb/pkg/apis/shared"
	"github.com/arangodb/kube-arangodb/pkg/deployment/features"
	"github.com/arangodb/kube-arangodb/pkg/deployment/resources/gateway"
	"github.com/arangodb/kube-arangodb/pkg/util"
	utilConstants "github.com/arangodb/kube-arangodb/pkg/util/constants"
	"github.com/arangodb/kube-arangodb/pkg/util/errors"
	fipsLogger "github.com/arangodb/kube-arangodb/pkg/util/fips/logger"
	"github.com/arangodb/kube-arangodb/pkg/util/globals"
	ugrpc "github.com/arangodb/kube-arangodb/pkg/util/grpc"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil"
	inspectorInterface "github.com/arangodb/kube-arangodb/pkg/util/k8sutil/inspector"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/inspector/generic"
	"github.com/arangodb/kube-arangodb/pkg/util/k8sutil/patcher"
)

func (r *Resources) ensureGatewayConfig(ctx context.Context, cachedStatus inspectorInterface.Inspector, configMaps generic.ModClient[*core.ConfigMap]) error {
	inventory, cfg, err := r.renderGatewayConfig(cachedStatus)
	if err != nil {
		return errors.WithStack(errors.Wrapf(err, "Failed to generate gateway config"))
	}

	services := r.renderServingServices(cachedStatus)

	if len(services) == 0 {
		return errors.Errorf("No services defined in configuration")
	}

	if r.context.GetStatus().Conditions.IsTrue(api.ConditionTypeGatewaySidecarEnabled) {
		// When RBAC is enforced, the management API (/_management/permissions/...) must not be reachable by
		// unauthenticated callers through the gateway: force auth on the route so the gateway rejects anonymous
		// requests before they reach the sidecar (the sidecar's own listeners also authenticate, as defense in
		// depth). Outside enforced RBAC the route stays open, preserving existing behaviour.
		mgmtAuthRequired := features.CentralServices().Enabled() && features.RBACEnforced().Enabled()

		cfg.Destinations[utilConstants.ManagementDestination] = gateway.ConfigDestination{
			Type:  util.NewType(util.BoolSwitch(r.context.GetSpec().TLS.IsSecure(), gateway.ConfigDestinationTypeHTTPS, gateway.ConfigDestinationTypeHTTP)),
			Match: util.NewType(gateway.ConfigMatchPrefix),
			Path:  util.NewType(utilConstants.ManagementDestination),
			AuthExtension: &gateway.ConfigAuthZExtension{
				AuthZExtension: map[string]string{
					pbImplEnvoyAuthV3Shared.AuthConfigAuthRequiredKey: util.BoolSwitch[string](mgmtAuthRequired, pbImplEnvoyAuthV3Shared.AuthConfigKeywordTrue, pbImplEnvoyAuthV3Shared.AuthConfigKeywordFalse),
					pbImplEnvoyAuthV3Shared.AuthConfigAuthPassModeKey: string(networkingApi.ArangoRouteSpecAuthenticationPassModePass),
				},
			},
			// Target the sidecar's external HTTP endpoint (routable, TLS-per-settings), not the internal
			// loopback one which is reachable only in-Pod.
			Targets: util.FormatList(services, func(a string) gateway.ConfigDestinationTarget {
				return gateway.ConfigDestinationTargetEndpoint{
					Host: a,
					Port: shared.InternalSidecarContainerPortHTTPExternal,
				}
			}),
		}
	}

	cfg.Destinations[utilConstants.EnvoyIdentityDestination] = gateway.ConfigDestination{
		Type:  util.NewType(gateway.ConfigDestinationTypeHTTP),
		Match: util.NewType(gateway.ConfigMatchPath),
		Path:  util.NewType("/_integration/authn/v1/identity"),
		AuthExtension: &gateway.ConfigAuthZExtension{
			AuthZExtension: map[string]string{
				pbImplEnvoyAuthV3Shared.AuthConfigAuthRequiredKey: pbImplEnvoyAuthV3Shared.AuthConfigKeywordFalse,
				pbImplEnvoyAuthV3Shared.AuthConfigAuthPassModeKey: string(networkingApi.ArangoRouteSpecAuthenticationPassModePass),
			},
		},
		Targets: gateway.ConfigDestinationTargets{
			gateway.ConfigDestinationTargetUnix{
				Path: path.Join(utilConstants.SidecarUnixSocketMountPath, utilConstants.SidecarUnixSocketMountHTTPFile),
			},
		},
	}

	cfg.Destinations[utilConstants.EnvoyLoginDestination] = gateway.ConfigDestination{
		Type:  util.NewType(gateway.ConfigDestinationTypeHTTP),
		Match: util.NewType(gateway.ConfigMatchPath),
		Path:  util.NewType("/_integration/authn/v1/login"),
		AuthExtension: &gateway.ConfigAuthZExtension{
			AuthZExtension: map[string]string{
				pbImplEnvoyAuthV3Shared.AuthConfigAuthRequiredKey: pbImplEnvoyAuthV3Shared.AuthConfigKeywordFalse,
				pbImplEnvoyAuthV3Shared.AuthConfigAuthPassModeKey: string(networkingApi.ArangoRouteSpecAuthenticationPassModePass),
			},
		},
		Targets: gateway.ConfigDestinationTargets{
			gateway.ConfigDestinationTargetUnix{
				Path: path.Join(utilConstants.SidecarUnixSocketMountPath, utilConstants.SidecarUnixSocketMountHTTPFile),
			},
		},
	}

	cfg.Destinations[utilConstants.EnvoyLogoutDestination] = gateway.ConfigDestination{
		Type:  util.NewType(gateway.ConfigDestinationTypeHTTP),
		Match: util.NewType(gateway.ConfigMatchPath),
		Path:  util.NewType("/_integration/authn/v1/logout"),
		AuthExtension: &gateway.ConfigAuthZExtension{
			AuthZExtension: map[string]string{
				pbImplEnvoyAuthV3Shared.AuthConfigAuthRequiredKey: pbImplEnvoyAuthV3Shared.AuthConfigKeywordFalse,
				pbImplEnvoyAuthV3Shared.AuthConfigAuthPassModeKey: string(networkingApi.ArangoRouteSpecAuthenticationPassModePass),
			},
		},
		Targets: gateway.ConfigDestinationTargets{
			gateway.ConfigDestinationTargetUnix{
				Path: path.Join(utilConstants.SidecarUnixSocketMountPath, utilConstants.SidecarUnixSocketMountHTTPFile),
			},
		},
	}

	inventory.Arangodb = pbInventoryV1.NewArangoDBConfiguration(r.context.GetSpec(), r.context.GetStatus())
	inventory.Security = pbInventoryV1.NewInventorySecurity(r.context.GetSpec(), r.context.GetStatus())

	// List connectors from the namespace
	if connectorList, err := r.context.ACS().CurrentClusterCache().Client().Arango().PlatformV1().ArangoPlatformLinks(r.context.GetAPIObject().GetNamespace()).List(ctx, meta.ListOptions{}); err == nil {
		connectors := make(map[string]*pbInventoryV1.InventoryConnector)
		for idx := range connectorList.Items {
			c := &connectorList.Items[idx]
			if c.Status.Conditions.IsTrue(platformApi.ReadyCondition) {
				connectors[c.GetName()] = pbInventoryV1.NewInventoryConnector(c)
			}
		}
		inventory.Connectors = connectors
	}

	// The inventory must be fully populated before it is referenced by the inline (Static) destination below.
	inventoryConfig := gateway.ConfigDestination{
		Match: util.NewType(gateway.ConfigMatchPath),
		AuthExtension: &gateway.ConfigAuthZExtension{
			AuthZExtension: map[string]string{
				pbImplEnvoyAuthV3Shared.AuthConfigAuthRequiredKey: pbImplEnvoyAuthV3Shared.AuthConfigKeywordTrue,
				pbImplEnvoyAuthV3Shared.AuthConfigAuthPassModeKey: string(networkingApi.ArangoRouteSpecAuthenticationPassModeRemove),
			},
		},
	}

	// Push (inline/ADS) inventory delivery applies only when the push feature is enabled AND the gateway is
	// dynamic. A static (non-dynamic) gateway is always served from the mounted ConfigMap and must report
	// the config checksum, so the feature flag alone is not enough - double-check the gateway is dynamic.
	pushMode := features.GatewayConfigPush().Enabled() && r.context.GetSpec().Gateway.IsDynamic()

	if pushMode {
		// Push mode: serve the inventory inline so it travels with the ADS-pushed config, instead of a file
		// that the dynamic loader would read out of band from the separately-synced ConfigMap mount.
		inventoryConfig.Type = util.NewType(gateway.ConfigDestinationTypeStatic)
		inventoryConfig.Static = &gateway.ConfigDestinationStatic[*pbInventoryV1.Inventory]{
			ContentType: "application/json",
			Code:        util.NewType[uint32](200),
			Response:    inventory,
			Marshaller:  ugrpc.Marshal[*pbInventoryV1.Inventory],
			Options: []util.Mod[protojson.MarshalOptions]{
				ugrpc.WithUseProtoNames(true),
				ugrpc.WithEmitDefaultValues(true),
			},
		}
	} else {
		inventoryConfig.Type = util.NewType(gateway.ConfigDestinationTypeFile)
		inventoryConfig.File = gateway.ConfigDestinationFile{
			File:        path.Join(utilConstants.GatewayVolumeMountDir, utilConstants.InventoryFileName),
			Code:        200,
			ContentType: "application/json",
		}
	}

	cfg.Destinations[utilConstants.EnvoyInventoryConfigDestination] = inventoryConfig

	inventoryPreData, err := ugrpc.Marshal(inventory, ugrpc.WithUseProtoNames(true), ugrpc.WithEmitDefaultValues(true))
	if err != nil {
		return errors.WithStack(errors.Wrapf(err, "Failed to render gateway inventory"))
	}

	if pushMode {
		// Inline (push) mode: the inventory is embedded in the pushed config and rendered below, so its
		// reported config revision must be set before the render. Use the inventory content hash (the same
		// value the /_inventory.hash endpoint serves): it is non-circular (independent of the config
		// checksum, which now covers the inventory) and idempotent for a given state, so it does not churn
		// across reconcile iterations.
		inventory.Configuration = &pbInventoryV1.InventoryConfiguration{
			Hash: util.SHA256(inventoryPreData),
		}
	}

	cfg.Destinations[utilConstants.EnvoyInventoryHashConfigDestination] = gateway.ConfigDestination{
		Type:  util.NewType(gateway.ConfigDestinationTypeStatic),
		Match: util.NewType(gateway.ConfigMatchPath),
		AuthExtension: &gateway.ConfigAuthZExtension{
			AuthZExtension: map[string]string{
				pbImplEnvoyAuthV3Shared.AuthConfigAuthRequiredKey: pbImplEnvoyAuthV3Shared.AuthConfigKeywordTrue,
				pbImplEnvoyAuthV3Shared.AuthConfigAuthPassModeKey: string(networkingApi.ArangoRouteSpecAuthenticationPassModeRemove),
			},
		},
		Static: &gateway.ConfigDestinationStatic[*pbInventoryV1.InventoryHash]{
			ContentType: "application/json",
			Code:        util.NewType[uint32](200),
			Response: &pbInventoryV1.InventoryHash{
				Hash: util.SHA256(inventoryPreData),
			},
			Marshaller: ugrpc.Marshal[*pbInventoryV1.InventoryHash],
			Options: []util.Mod[protojson.MarshalOptions]{
				ugrpc.WithUseProtoNames(true),
				ugrpc.WithEmitDefaultValues(true),
			},
		},
	}

	gatewayCfgYaml, gatewayCfgYamlChecksum, _, err := cfg.RenderYAML()
	if err != nil {
		return errors.WithStack(errors.Wrapf(err, "Failed to render gateway config"))
	}

	gatewayCfgCDSYaml, _, _, err := cfg.RenderCDSYAML()
	if err != nil {
		return errors.WithStack(errors.Wrapf(err, "Failed to render gateway cds config"))
	}

	gatewayCfgLDSYaml, _, _, err := cfg.RenderLDSYAML()
	if err != nil {
		return errors.WithStack(errors.Wrapf(err, "Failed to render gateway lds config"))
	}

	gatewaySDSFiles, err := cfg.RenderSDS()
	if err != nil {
		return errors.WithStack(errors.Wrapf(err, "Failed to render gateway sds config"))
	}

	if !pushMode {
		// ConfigMap mode: the inventory is served from the mounted file (rendered after the config), so its
		// reported revision is the config checksum - which the gateway readiness check compares against
		// GatewayConfigChecksum. In push mode this was already set (inline) before the render.
		inventory.Configuration = &pbInventoryV1.InventoryConfiguration{
			Hash: gatewayCfgYamlChecksum,
		}
	}

	inventoryData, err := ugrpc.Marshal(inventory, ugrpc.WithUseProtoNames(true), ugrpc.WithEmitDefaultValues(true))
	if err != nil {
		return errors.WithStack(errors.Wrapf(err, "Failed to render gateway inventory"))
	}

	gatewayChecksum := util.SHA256FromStringArray(gatewayCfgYamlChecksum, util.SHA256(inventoryData))

	if err := r.ensureGatewayConfigMap(ctx, cachedStatus, configMaps, GetGatewayConfigMapName(r.context.GetAPIObject().GetName()), map[string]string{
		utilConstants.GatewayConfigFileName: string(gatewayCfgYaml),
		utilConstants.GatewayConfigChecksum: gatewayCfgYamlChecksum,
		utilConstants.InventoryFileName:     string(inventoryData),
		utilConstants.InventoryChecksum:     gatewayChecksum,
	}); err != nil {
		return err
	}

	if err := r.ensureGatewayConfigMap(ctx, cachedStatus, configMaps, GetGatewayConfigMapName(r.context.GetAPIObject().GetName(), "cds"), map[string]string{
		utilConstants.GatewayConfigFileName: string(gatewayCfgCDSYaml),
		utilConstants.GatewayConfigChecksum: gatewayCfgYamlChecksum,
	}); err != nil {
		return err
	}

	if err := r.ensureGatewayConfigMap(ctx, cachedStatus, configMaps, GetGatewayConfigMapName(r.context.GetAPIObject().GetName(), "lds"), map[string]string{
		utilConstants.GatewayConfigFileName: string(gatewayCfgLDSYaml),
		utilConstants.GatewayConfigChecksum: gatewayCfgYamlChecksum,
	}); err != nil {
		return err
	}

	// SDS secret definitions are only rendered when TLS is enabled. The gateway pod mounts the
	// resulting ConfigMap only in that case (see createGatewayVolumes), so skip it otherwise to
	// avoid managing (and repeatedly patching) an empty ConfigMap.
	if len(gatewaySDSFiles) > 0 {
		if err := r.ensureGatewayConfigMap(ctx, cachedStatus, configMaps, GetGatewayConfigMapName(r.context.GetAPIObject().GetName(), "sds"), gatewaySDSFiles); err != nil {
			return err
		}
	}

	return nil
}

func (r *Resources) ensureGatewayConfigMap(ctx context.Context, cachedStatus inspectorInterface.Inspector, configMaps generic.ModClient[*core.ConfigMap], name string, data map[string]string) error {
	log := r.log.Str("section", "gateway-config").Str("name", name)

	elements, err := r.renderConfigMap(data)
	if err != nil {
		return errors.WithStack(errors.Wrapf(err, "Failed to render gateway config"))
	}

	if cm, exists := cachedStatus.ConfigMap().V1().GetSimple(name); !exists {
		// Create
		cm = &core.ConfigMap{
			ObjectMeta: meta.ObjectMeta{
				Name: name,
			},
			Data: elements,
		}

		owner := r.context.GetAPIObject().AsOwner()

		err = globals.GetGlobalTimeouts().Kubernetes().RunWithTimeout(ctx, func(ctxChild context.Context) error {
			return k8sutil.CreateConfigMap(ctxChild, configMaps, cm, &owner)
		})
		if kerrors.IsAlreadyExists(err) {
			// CM added while we tried it also
			return nil
		} else if err != nil {
			// Failed to create
			return errors.WithStack(err)
		}

		return errors.Reconcile()
	} else {
		// CM Exists, checks checksum - if key is not in the map we return empty string
		if currentSha, expectedSha := util.Optional(cm.Data, utilConstants.ConfigMapChecksumKey, ""), util.Optional(elements, utilConstants.ConfigMapChecksumKey, ""); currentSha != expectedSha || currentSha == "" {
			// We need to do the update
			if _, changed, err := patcher.Patcher[*core.ConfigMap](ctx, cachedStatus.ConfigMapsModInterface().V1(), cm, meta.PatchOptions{},
				patcher.PatchConfigMapData(elements)); err != nil {
				log.Err(err).Debug("Failed to patch GatewayConfig ConfigMap")
				return errors.WithStack(err)
			} else if changed {
				log.Str("configmap", cm.GetName()).Str("before", currentSha).Str("after", expectedSha).Info("Updated GatewayConfig")
			}
		}
	}
	return nil
}

// gatewayConfigOptions returns the gateway options defined by the deployment spec.
func gatewayConfigOptions(spec api.DeploymentSpec) (*gateway.ConfigOptions, error) {
	options := &gateway.ConfigOptions{
		MergeSlashes:    util.NewType(true),
		WebSocketsHTTP2: util.NewType(features.GatewayWebSockets().Enabled()),
		// Follow the deployment switch the ArangoDB servers use for their own listen address.
		DisableIPv6: util.NewType(spec.IsDisableIPv6()),
	}

	// The TLS parameters towards https destinations: spec.gateway.upstream.tls.
	upstreamTLS, err := gatewayUpstreamTLSOptions(spec.Gateway.GetUpstream().GetTLS(), features.FIPS140().Enabled())
	if err != nil {
		return nil, err
	}
	options.UpstreamTLS = upstreamTLS

	// The access log is opt-in: spec.gateway.logs.access.enabled. The line format comes from the spec as
	// well, which defines the default one.
	if access := spec.Gateway.GetLogs().GetAccess(); access.IsEnabled() {
		options.AccessLog = util.NewType(true)
		options.AccessLogFormat = util.NewType(access.GetFormat())
	}

	// The security events are written in the default format, so the format of the access log is not set for them
	if fipsLogger.Enabled() {
		options.SecurityEvents = util.NewType(true)
	}

	return options, nil
}

// gatewayUpstreamTLSOptions returns the TLS parameters the gateway uses towards its https destinations:
// TLS 1.2 up to TLS 1.3 unless the spec narrows the range, and the curves of the spec. Without curves in the
// spec the default ones are used, which are limited to the NIST curves in FIPS 140 mode. In that mode curves
// of the spec which are not NIST curves are refused, so they never reach the gateway.
func gatewayUpstreamTLSOptions(spec *api.DeploymentSpecGatewayUpstreamTLS, fips140 bool) (*gateway.ConfigOptionsUpstreamTLS, error) {
	if fips140 {
		if err := spec.ValidateFIPS140(); err != nil {
			return nil, errors.Wrapf(err, "spec.gateway.upstream.tls")
		}
	}

	return &gateway.ConfigOptionsUpstreamTLS{
		MinVersion: util.NewType(spec.GetMinVersion()),
		MaxVersion: util.NewType(spec.GetMaxVersion()),
		Curves:     spec.GetCurves(fips140),
	}, nil
}

func (r *Resources) renderServingServices(cachedStatus inspectorInterface.Inspector) []string {
	spec := r.context.GetSpec()

	var services []string
	for _, e := range r.context.GetStatus().Members.AsListInGroup(spec.Mode.Get().ServingGroup()) {
		memberName := e.Member.ArangoMemberName(r.context.GetAPIObject().GetName(), e.Group)

		member, ok := cachedStatus.ArangoMember().V1().GetSimple(memberName)
		if !ok {
			continue
		}

		svc, ok := cachedStatus.Service().V1().GetSimple(member.GetName())
		if !ok {
			continue
		}

		if spec.CommunicationMethod.Type() == api.DeploymentCommunicationMethodTypeIP &&
			svc.Spec.ClusterIP != core.ClusterIPNone &&
			svc.Spec.ClusterIP != "" {
			services = append(services, svc.Spec.ClusterIP)
		} else {
			if domain := spec.ClusterDomain; domain != nil {
				services = append(services, fmt.Sprintf("%s.%s.svc.%s", svc.GetName(), svc.GetNamespace(), *domain))
			} else {
				services = append(services, fmt.Sprintf("%s.%s.svc", svc.GetName(), svc.GetNamespace()))
			}
		}
	}

	sort.Strings(services)

	return services
}

func (r *Resources) renderGatewayConfig(cachedStatus inspectorInterface.Inspector) (*pbInventoryV1.Inventory, gateway.Config, error) {
	var inventory pbInventoryV1.Inventory

	inventory.Networking = &pbInventoryV1.InventoryNetworking{}
	inventory.Platform = &pbInventoryV1.InventoryPlatform{}

	deploymentName := r.context.GetAPIObject().GetName()

	log := r.log.Str("section", "gateway-config-render")

	spec := r.context.GetSpec()

	services := r.renderServingServices(cachedStatus)

	if len(services) == 0 {
		return nil, gateway.Config{}, errors.Errorf("No services defined in configuration")
	}

	var cfg gateway.Config

	options, err := gatewayConfigOptions(spec)
	if err != nil {
		return nil, gateway.Config{}, err
	}
	cfg.Options = options

	cfg.IntegrationSidecar = gateway.ConfigDestinationTargetUnix{
		Path: path.Join(utilConstants.SidecarUnixSocketMountPath, utilConstants.SidecarUnixSocketMountFile),
	}

	cfg.DefaultDestination = gateway.ConfigDestination{
		Targets: util.FormatList(services, func(a string) gateway.ConfigDestinationTarget {
			return gateway.ConfigDestinationTargetEndpoint{
				Host: a,
				Port: shared.ArangoPort,
			}
		}),
		Protocol:      util.NewType(util.BoolSwitch(features.GatewayDefaultHTTP2().Enabled(), gateway.ConfigDestinationProtocolHTTP2, gateway.ConfigDestinationProtocolHTTP1)),
		AuthExtension: &gateway.ConfigAuthZExtension{},
		Timeout: &meta.Duration{
			Duration: utilConstants.MaxEnvoyUpstreamTimeout,
		},
	}

	if spec.Gateway.IsDefaultTargetAuthenticationEnabled() {
		cfg.DefaultDestination.AuthExtension.AuthZExtension = map[string]string{
			pbImplEnvoyAuthV3Shared.AuthConfigAuthRequiredKey: pbImplEnvoyAuthV3Shared.AuthConfigKeywordFalse,
			pbImplEnvoyAuthV3Shared.AuthConfigAuthPassModeKey: string(networkingApi.ArangoRouteSpecAuthenticationPassModePass),
		}
	}

	if spec.TLS.IsSecure() {
		// Enabled TLS, add config. Certificates are delivered to Envoy via filesystem SDS so a
		// rotated keyfile is reloaded in place; WatchDir points at the mounted secret directory.
		keyPath := filepath.Join(shared.TLSKeyfileVolumeMountDir, utilConstants.SecretTLSKeyfile)
		cfg.DefaultTLS = &gateway.ConfigTLS{
			Name:            utilConstants.GatewaySDSInternalName,
			CertificatePath: keyPath,
			PrivateKeyPath:  keyPath,
			WatchDir:        shared.TLSKeyfileVolumeMountDir,
			SDSPath:         path.Join(utilConstants.GatewaySDSVolumeMountDir, gateway.SDSFileName(utilConstants.GatewaySDSInternalName)),
		}
		cfg.DefaultDestination.Type = util.NewType(gateway.ConfigDestinationTypeHTTPS)

		// Check SNI
		if sni := spec.TLS.GetSNI().Mapping; len(sni) > 0 {
			for _, volume := range util.SortKeys(sni) {
				servers, ok := sni[volume]
				if !ok {
					continue
				}

				name := fmt.Sprintf("sni-%s", volume)
				watchDir := path.Join(shared.TLSSNIKeyfileVolumeMountDir, volume)
				f := path.Join(watchDir, utilConstants.SecretTLSKeyfile)

				var s gateway.ConfigSNI
				s.ConfigTLS = gateway.ConfigTLS{
					Name:            name,
					CertificatePath: f,
					PrivateKeyPath:  f,
					WatchDir:        watchDir,
					SDSPath:         path.Join(utilConstants.GatewaySDSVolumeMountDir, gateway.SDSFileName(name)),
				}
				s.ServerNames = servers
				cfg.SNI = append(cfg.SNI, s)
			}
		}
	}

	// When RBAC is actively enforced (the authorization sidecar runs in Central mode) every request
	// must carry an identity to authorize, so routes reject unauthenticated callers regardless of the
	// route's own authentication.type.
	rbacEnforced := features.CentralServices().Enabled() && features.RBACEnforced().Enabled() &&
		r.context.GetStatus().Conditions.IsTrue(api.ConditionTypeGatewaySidecarEnabled)

	// Check ArangoRoutes
	cfg.Destinations = gateway.ConfigDestinations{}
	if c, err := cachedStatus.ArangoRoute().V1(); err == nil {
		var routes = make(map[string]*pbInventoryV1.InventoryNetworkingRoute)

		if err := c.Iterate(func(at *networkingApi.ArangoRoute) error {
			log := log.Str("ArangoRoute", at.GetName())
			if !at.Status.Conditions.IsTrue(networkingApi.ReadyCondition) {
				l := log
				if c, ok := at.Status.Conditions.Get(networkingApi.ReadyCondition); ok {
					l.Str("message", c.Message)
				}
				l.Warn("ArangoRoute is not ready")

				return nil
			}

			if target := at.Status.Target; target != nil {
				var dest gateway.ConfigDestination

				if target.Route.Path == "" {
					log.Warn("ArangoRoute Route Path not defined")
					return nil
				}

				// Emit the cluster's upstream stats under the owning ArangoRoute's namespace/name
				// (alt_stat_name) instead of the opaque hashed cluster name, so per-route gateway
				// traffic is attributable to the route.
				dest.AltStatName = util.NewType(fmt.Sprintf("%s/%s", at.GetNamespace(), at.GetName()))

				switch target.Type {
				case networkingApi.ArangoRouteStatusTargetRedirectType:
					dest.Redirect = &gateway.ConfigDestinationRedirect{
						Code: target.Redirect.Code,
					}
					dest.Path = util.NewType(target.Path)
					dest.Match = util.NewType(gateway.ConfigMatchPath)
					dest.Type = util.NewType(gateway.ConfigDestinationTypeRedirect)
					dest.ResponseHeaders = map[string]string{
						utilConstants.EnvoyRouteHeader:   at.GetName(),
						utilConstants.EnvoyRouteHeaderV2: at.GetName(),
					}
					dest.AuthExtension = &gateway.ConfigAuthZExtension{
						AuthZExtension: map[string]string{
							pbImplEnvoyAuthV3Shared.AuthConfigAuthRequiredKey: pbImplEnvoyAuthV3Shared.AuthConfigKeywordFalse,
							pbImplEnvoyAuthV3Shared.AuthConfigAuthPassModeKey: string(networkingApi.ArangoRouteSpecAuthenticationPassModeRemove),
						},
					}
				case networkingApi.ArangoRouteStatusTargetEndpointsType, networkingApi.ArangoRouteStatusTargetServiceType:
					if destinations := target.Destinations; len(destinations) > 0 {
						for _, destination := range destinations {
							var t gateway.ConfigDestinationTargetEndpoint

							t.Host = destination.Host
							t.Port = destination.Port

							dest.Targets = append(dest.Targets, t)
						}
					}
					dest.Match = util.NewType(gateway.ConfigMatchPrefix)
					dest.Type = util.NewType(gateway.ConfigDestinationTypeHTTP)
					if tls := target.TLS; tls != nil {
						dest.Type = util.NewType(gateway.ConfigDestinationTypeHTTPS)
						dest.TLS.Insecure = util.NewType(tls.IsInsecure())
					}
					switch target.Protocol {
					case networkingApi.ArangoRouteDestinationProtocolHTTP1:
						dest.Protocol = util.NewType(gateway.ConfigDestinationProtocolHTTP1)
					case networkingApi.ArangoRouteDestinationProtocolHTTP2:
						dest.Protocol = util.NewType(gateway.ConfigDestinationProtocolHTTP2)
					}
					if opts := target.Options; opts != nil {
						for _, upgrade := range opts.Upgrade {
							dest.UpgradeConfigs = append(dest.UpgradeConfigs, gateway.ConfigDestinationUpgrade{
								Type:    string(upgrade.Type),
								Enabled: util.NewType(util.WithDefault(upgrade.Enabled)),
							})
						}
					}
					dest.Path = util.NewType(target.Path)
					dest.Timeout = target.Timeout.DeepCopy()
					dest.AuthExtension = &gateway.ConfigAuthZExtension{
						AuthZExtension: map[string]string{
							pbImplEnvoyAuthV3Shared.AuthConfigAuthRequiredKey: util.BoolSwitch[string](gatewayRouteAuthRequired(target.Authentication.Type.Get(), rbacEnforced), pbImplEnvoyAuthV3Shared.AuthConfigKeywordTrue, pbImplEnvoyAuthV3Shared.AuthConfigKeywordFalse),
							pbImplEnvoyAuthV3Shared.AuthConfigAuthPassModeKey: string(target.Authentication.PassMode),
						},
					}
					dest.ResponseHeaders = map[string]string{
						utilConstants.EnvoyRouteHeader:   at.GetName(),
						utilConstants.EnvoyRouteHeaderV2: at.GetName(),
					}
				default:
					return errors.Errorf("Unknown route destination type %s", target.Type)
				}
				cfg.Destinations[target.Route.Path] = dest

				routes[at.GetName()] = &pbInventoryV1.InventoryNetworkingRoute{
					Route: &pbInventoryV1.InventoryNetworkingRoute_Path{
						Path: &pbInventoryV1.InventoryNetworkingRoutePath{
							Path: target.Route.Path,
						},
					},
				}
			}

			return nil

		}, func(at *networkingApi.ArangoRoute) bool {
			return at.Spec.GetDeployment() == deploymentName
		}); err != nil {
			return nil, gateway.Config{}, errors.Wrapf(err, "Unable to iterate over ArangoRoutes")
		}

		inventory.Networking.Routes = routes
	}
	if c, err := cachedStatus.ArangoPlatformService().V1(); err == nil {
		var services = make(map[string]*pbInventoryV1.InventoryPlatformService)

		if err := c.Iterate(func(at *platformApi.ArangoPlatformService) error {
			var svc pbInventoryV1.InventoryPlatformService

			svc.Ready = at.Status.Conditions.IsTrue(platformApi.ReadyCondition)
			if r := at.Status.ChartInfo; r != nil {
				if z := r.Details; z != nil {
					svc.Version = z.Version
				}
			}

			services[at.GetName()] = &svc
			return nil
		}, func(at *platformApi.ArangoPlatformService) bool {
			return at.Spec.Deployment.GetName() == deploymentName
		}); err != nil {
			return nil, gateway.Config{}, errors.Wrapf(err, "Unable to iterate over ArangoPlatformServices")
		}

		inventory.Platform.Services = services
	}
	if c, err := cachedStatus.ArangoProfile().V1(); err == nil {
		var profiles = make(map[string]*pbInventoryV1.InventoryProfile)

		if err := c.Iterate(func(at *schedulerApi.ArangoProfile) error {
			profiles[at.GetName()] = pbInventoryV1.NewInventoryProfile(at)
			return nil
		}, func(at *schedulerApi.ArangoProfile) bool {
			return true
		}); err != nil {
			return nil, gateway.Config{}, errors.Wrapf(err, "Unable to iterate over ArangoProfiles")
		}

		inventory.Profiles = profiles
	}

	return &inventory, cfg, nil
}

// gatewayRouteAuthRequired reports whether the gateway must reject unauthenticated requests to a user
// route. Authentication is required when the route opted in with authentication.type=required, or when
// RBAC is enforced - in that case every request needs an identity to authorize against.
func gatewayRouteAuthRequired(authType networkingApi.ArangoRouteSpecAuthenticationType, rbacEnforced bool) bool {
	return authType == networkingApi.ArangoRouteSpecAuthenticationTypeRequired || rbacEnforced
}
