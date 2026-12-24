---
has_children: true
layout: page
nav_order: 4
parent: Resources
title: List of all features
---

## List of Community Edition features

| Feature | Operator Version | Introduced | ArangoDB Version | Kubernetes Version | ArangoDB Edition | State | Enabled | Flag | Remarks |
|:--- |:--- |:--- |:--- |:--- |:--- |:--- |:--- |:--- |:--- |
| [Apply Profile All To Init Containers](apply_profile_all_to_init_containers.md) | 1.5.0 | 1.5.0 | >= 3.8.0 | Any | Community, Enterprise | Alpha | False | --deployment.feature.apply-profile-all-to-init-containers | Also apply the ArangoProfile container.all template to init containers, not only to regular containers |
| [ArangoDeployment Status Subresource](arangodeployment_status_subresource.md) | 1.5.0 | 1.5.0 | >= 3.8.0 | Any | Community, Enterprise | Production | False | --deployment.feature.enable-arango-deployment-status | Ensures the status subresource on the ArangoDeployment v1 CRD when enabled; when disabled the operator leaves it as the chart ships it (neither adds nor removes it) |
| [FIPS 140 Mode](fips140.md) | 1.5.0 | 1.5.0 | >= 3.8.0 | Any | Community, Enterprise | Alpha | False | --deployment.feature.fips140 | Defaults to the Go runtime FIPS mode (GODEBUG=fips140=on or only): enabled by default when the binary runs in FIPS mode, disabled otherwise; overridable with the flag |
| [Hibernate](hibernate.md) | 1.5.0 | 1.5.0 | >= 3.8.0 | Any | Community, Enterprise | Alpha | False | --deployment.feature.hibernate | Honors spec.hibernate on an ArangoDeployment - enables maintenance mode, shuts members down group by group into the Hibernated phase, and forces the deployment's platform Services and Workflows into their hibernated form |
| [Meta Encryption](meta_encryption.md) | 1.5.0 | 1.5.0 | >= 3.8.0 | Any | Community, Enterprise | Alpha | False | --deployment.feature.meta-encryption | Wraps the objects stored in Meta V1 with a secret in a second layer of encryption, with a key per deployment that the Operator rotates once a year |
| [Native Sidecars](native_sidecars.md) | 1.5.0 | 1.5.0 | >= 3.8.0 | >= 1.29.0 | Community, Enterprise | Alpha | False | --deployment.feature.native-sidecars | Runs the metrics exporter and the integration (central-services) sidecars as Kubernetes native sidecars (init containers with the Always restart policy), so the ArangoDB container starts only after the integration sidecar is ready |
| [Platform Workflow Discovery](platform_workflow_discovery.md) | 1.5.0 | 1.5.0 | >= 3.8.0 | Any | Community, Enterprise | Alpha | True | --deployment.feature.platform-workflow-discovery | Discovers existing platform service Helm releases by label and creates a chart-less ArangoPlatformWorkflow for each (requires scheduler-v2-workflow) |
| [Rotate On Profile Change](rotate_on_profile_change.md) | 1.5.0 | 1.5.0 | >= 3.8.0 | Any | Community, Enterprise | Alpha | False | --deployment.feature.rotate-on-profile-change | Evicts pods selected by an ArangoProfile whose applied profile checksum differs from the current resolved checksum, so profile changes propagate to running pods |
| [SchedulerV2 Workflow Integration](schedulerv2_workflow_integration.md) | 1.5.0 | 1.5.0 | >= 3.8.0 | Any | Community, Enterprise | Alpha | False | --deployment.feature.scheduler-v2-workflow | SchedulerV2 Integration manages ArangoPlatformWorkflow resources instead of calling Helm directly |
| [ArangoPlatform](arangoplatform.md) | 1.5.0 | 1.2.43 | >= 3.8.0 | Any | Community, Enterprise | Production | True | N/A | ArangoPlatform Solution with support for ArangoDeployment Gateway Group |
| [ArangoRoute](../api/ArangoRoute.V1.md) | 1.5.0 | 1.2.43 | >= 3.8.0 | Any | Community, Enterprise | Production | True | N/A | ArangoRoute gateway routes (networking.arangodb.com/v1) |
| [ArangoProfile](../arango-profile-resource.md) | 1.5.0 | 1.2.40 | >= 3.8.0 | Any | Community, Enterprise | Production | True | N/A | ArangoProfile templates injected into pods (scheduler.arangodb.com/v1) |
| [Pass Sidecar Debug Options](pass_sidecar_debug_options.md) | 1.4.9 | 1.4.9 | >= 3.8.0 | Any | Community, Enterprise | Production | False | --deployment.feature.pass-sidecar-debug-options | Propagates the operator --log.level options to the integration and internal authorization sidecars (diagnostics only) |
| [Gateway Config Push](gateway_config_push.md) | 1.4.6 | 1.4.6 | >= 3.8.0 | Any | Community, Enterprise | Production | True | --deployment.feature.gateway-config-push | Delivers the dynamic gateway config to the gateway sidecar over ADS instead of the mounted ConfigMap |
| [Collector](collector.md) | 1.4.5 | 1.4.5 | >= 3.8.0 | Any | Community, Enterprise | Production | True | --deployment.feature.collector | Adds the collector postStart lifecycle hook to members, which records the member startup values |
| [Core RBAC](rbac_coredb.md) | 1.4.5 | 1.4.5 | >= 3.12.0 | Any | Community, Enterprise | Alpha | False | --deployment.feature.rbac-coredb | Points the serving member's arangod at the local authorization integration sidecar (--server.external-rbac-service), so database operations are authorized through ArangoPlatform RBAC |
| [Gateway WebSockets](gateway_websockets.md) | 1.4.5 | 1.4.5 | >= 3.8.0 | Any | Community, Enterprise | Production | True | --deployment.feature.gateway-websockets | Enables WebSocket upgrades over HTTP/2 (RFC 8441 Extended CONNECT) on the gateway downstream listener |
| [Backup Policy Until Propagation](backup_policy_until_propagation.md) | 1.4.4 | 1.4.4 | >= 3.8.0 | Any | Community, Enterprise | Alpha | True | --deployment.feature.backup-policy-until-propagation | Sets Until field in the Backup based on next schedule time |
| [Central Services](central_services.md) | 1.4.4 | 1.4.4 | >= 3.8.0 | Any | Enterprise | Alpha | False | --deployment.feature.central-services | Enables Central Services (the central ArangoPlatform authorization service in the integration sidecar) |
| [Enforced RBAC](enforced_rbac.md) | 1.4.4 | 1.4.4 | >= 3.8.0 | Any | Enterprise | Alpha | False | --deployment.feature.rbac-enforced | Enforces ArangoPlatform RBAC authorization (requires central-services); when disabled RBAC runs in permissive mode (policies evaluated, denials logged but not blocked) |
| [Gateway Default HTTP2](gateway_default_http2.md) | 1.4.4 | 1.4.4 | >= 3.8.0 | Any | Community, Enterprise | Production | True | --deployment.feature.gateway-default-http2 | Uses HTTP/2 for the gateway default upstream to ArangoDB |
| [Harden ArangoDB Server Containers](harden.md) | 1.4.4 | 1.4.4 | >= 3.8.0 | Any | Community, Enterprise | Alpha | False | --deployment.feature.harden | Adds hardening arguments to the ArangoDB server containers |
| [JWT Asymmetric Key](jwt_asymmetric_key.md) | 1.4.4 | 1.4.4 | >= 3.8.0 | Any | Community, Enterprise | Alpha | False | --deployment.feature.jwt-asymmetric-key | Uses Asymmetric Key as a default in ArangoDB |
| [Random Pod Names](random_pod_names.md) | 1.4.4 | 1.4.4 | >= 3.8.0 | Any | Community, Enterprise | Alpha | False | --deployment.feature.random-pod-names | Enables generating random pod names |
| [Replace Migration](replace_migration.md) | 1.4.4 | 1.4.4 | >= 3.8.0 | Any | Community, Enterprise | Alpha | True | --deployment.feature.replace-migration | During member replacement shards are migrated directly to the new server |
| [Sensitive Information Protection](sensitive_information_protection.md) | 1.4.4 | 1.4.4 | >= 3.8.0 | Any | Community, Enterprise | Alpha | False | --deployment.feature.sensitive-information-protection | Hide sensitive information from metrics and logs |
| [Gateway Sidecar](gateway_sidecar.md) | 1.4.2 | 1.4.2 | >= 3.8.0 | Any | Enterprise | Production | False | --deployment.feature.gateway-sidecar | Enables Gateway Integration |
| [Upgrade Check Skip](upgrade_check_skip.md) | 1.4.2 | 1.4.2 | >= 3.8.0 | Any | Community, Enterprise | Production | False | --deployment.feature.upgrade-check-skip | Upgrades the deployment even if the internal upgrade checks do not allow it |
| [ArangoPlatform OpenID SSO](arangoplatform_openid_sso.md) | 1.2.49 | 1.2.49 | >= 3.8.0 | Any | Community, Enterprise | Beta | True | N/A | Support for ArangoPlatform SSO with OpenID |
| [ArangoPlatform OpenID SSO Refresh](arangoplatform_openid_sso_refresh.md) | 1.2.49 | 1.2.49 | >= 3.8.0 | Any | Community, Enterprise | Alpha | True | N/A | Support for ArangoPlatform SSO with OpenID Refresh |
| [Upgrade Index Order Issue](upgrade_index_order_issue.md) | 1.2.45 | 1.2.45 | >= 3.12.2 | Any | Community, Enterprise | Production | True | --deployment.feature.upgrade-index-order-issue | Changes the default DBServer upgrade mode to rotate while upgrading from 3.12.2/3.12.3 to 3.12.4+ |
| [Gateway](gateway.md) | 1.2.43 | 1.2.43 | >= 3.8.0 | Any | Community, Enterprise | Production | True | --deployment.feature.gateway | Defines if gateway extension is enabled |
| [Upgrade Alternative Order](upgrade_alternative_order.md) | 1.2.43 | 1.2.43 | >= 3.8.0 | Any | Community, Enterprise | Production | False | --deployment.feature.upgrade-alternative-order | Upgrades the Coordinators before the DBServers |
| [Cleanup Imported Backups](cleanup_imported_backups.md) | 1.2.41 | 1.2.41 | >= 3.8.0 | Any | Community, Enterprise | Production | False | --deployment.feature.backup-cleanup | Cleanup backups created outside of the Operator and imported into Kubernetes ArangoBackup |
| [Upscale resources spec in init containers](upscale_resources_spec_in_init_containers.md) | 1.2.36 | 1.2.36 | >= 3.8.0 | Any | Community, Enterprise | Production | True | --deployment.feature.init-containers-upscale-resources | Upscale resources spec to built-in init containers if they are not specified or lower |
| [Create backups asynchronously](create_backups_asynchronously.md) | 1.2.35 | 1.2.41 | >= 3.8.0 | Any | Community, Enterprise | Production | True | --deployment.feature.async-backup-creation | Create backups asynchronously to avoid blocking the operator and reaching the timeout |
| [Enforced ResignLeadership](enforced_resignleadership.md) | 1.2.34 | 1.2.34 | >= 3.8.0 | Any | Community, Enterprise | Production | True | --deployment.feature.enforced-resign-leadership | Enforce ResignLeadership and ensure that Leaders are moved from restarted DBServer |
| [Copy resources spec to init containers](copy_resources_spec_to_init_containers.md) | 1.2.33 | 1.2.33 | >= 3.8.0 | Any | Community, Enterprise | Production | True | --deployment.feature.init-containers-copy-resources | Copy resources spec to built-in init containers if they are not specified |
| [Rebalancer V2](rebalancer_v2.md) | 1.2.31 | 1.2.31 | >= 3.10.0 | Any | Community, Enterprise | Alpha | False | --deployment.feature.rebalancer-v2 | N/A |
| [Secured containers](secured_containers.md) | 1.2.31 | 1.2.31 | >= 3.8.0 | Any | Community, Enterprise | Alpha | False | --deployment.feature.secured-containers | If set to True Operator will run containers in secure mode |
| [Version Check V2](version_check_v2.md) | 1.2.31 | 1.2.31 | >= 3.8.0 | Any | Community, Enterprise | Alpha | False | --deployment.feature.upgrade-version-check-v2 | Enable initContainer with pre version check based by Operator |
| [Operator Ephemeral Volumes](ephemeral_volumes.md) | 1.2.31 | 1.2.2 | >= 3.8.0 | Any | Community, Enterprise | Beta | False | --deployment.feature.ephemeral-volumes | N/A |
| [Agency Poll](agency_poll.md) | 1.2.30 | 1.2.30 | >= 3.8.0 | Any | Community, Enterprise | Production | True | --deployment.feature.agency-poll | Enable Agency Poll for Enterprise deployments |
| [Local Storage Pass Reclaim Policy](local_storage_pass_reclaim_policy.md) | 1.2.29 | 1.2.29 | >= 3.8.0 | Any | Community, Enterprise | Production | False | --deployment.feature.local-storage.pass-reclaim-policy | [LocalStorage] Uses the ReclaimPolicy of the StorageClass instead of the hardcoded Retain |
| [Local Volume Replacement Check](local_volume_replacement_check.md) | 1.2.28 | 1.2.28 | >= 3.8.0 | Any | Community, Enterprise | Production | False | --deployment.feature.local-volume-replacement-check | Replace volume for local-storage if volume is unschedulable (ex. node is gone) |
| [Force Rebuild Out Synced Shards](rebuild_out_synced_shards.md) | 1.2.27 | 1.2.27 | >= 3.8.0 | Any | Community, Enterprise | Production | False | --deployment.feature.force-rebuild-out-synced-shards | It should be used only if user is aware of the risks. |
| [Spec Default Restore](deployment_spec_defaults.md) | 1.2.25 | 1.2.21 | >= 3.8.0 | Any | Community, Enterprise | Beta | True | --deployment.feature.deployment-spec-defaults-restore | If set to False Operator will not change ArangoDeployment Spec |
| [Version Check](version_check.md) | 1.2.23 | 1.1.4 | >= 3.8.0 | Any | Community, Enterprise | Production | True | --deployment.feature.upgrade-version-check | N/A |
| [ArangoDB 3.10 Support](version_3_10.md) | 1.2.16 | 1.2.16 | >= 3.10.0 | Any | Community, Enterprise | Production | True | --deployment.feature.version.3-10 | Uses ArangoDB 3.10+ capabilities (DBServer member maintenance during restarts, startup progress in the DBServer probes) |
| [Timezone Management](timezone_management.md) | 1.2.16 | 1.2.16 | >= 3.8.0 | Any | Community, Enterprise | Production | False | --deployment.feature.timezone-management | Enable timezone management for pods |
| [Restart Policy Always](restart_policy_always.md) | 1.2.14 | 1.2.14 | >= 3.8.0 | Any | Community, Enterprise | Production | False | --deployment.feature.restart-policy-always | Allow to restart containers with always restart policy |
| [Failover Leader service](failover_leader_service.md) | 1.2.13 | 1.2.13 | < 3.12.0 | Any | Community, Enterprise | Production | False | --deployment.feature.failover-leadership | N/A |
| [Graceful Restart](graceful_restart.md) | 1.2.5 | 1.0.7 | >= 3.8.0 | Any | Community, Enterprise | Production | True | --deployment.feature.graceful-shutdown | N/A |
| [Short Pod Names](short_pod_names.md) | 1.2.4 | 1.2.4 | >= 3.8.0 | Any | Community, Enterprise | Production | False | --deployment.feature.short-pod-names | Enable Short Pod Names |
| [Optional Graceful Restart](optional_graceful_restart.md) | 1.2.0 | 1.2.5 | >= 3.8.0 | Any | Community, Enterprise | Production | False | --deployment.feature.optional-graceful-shutdown | N/A |
| [Operator Internal Metrics Exporter](operator_internal_metrics_exporter.md) | 1.2.0 | 1.2.0 | >= 3.8.0 | Any | Community, Enterprise | Production | True | --deployment.feature.metrics-exporter | N/A |
| [Operator Maintenance Management Support](operator_maintenance_management_support.md) | 1.2.0 | 1.0.7 | >= 3.8.0 | Any | Community, Enterprise | Production | True | --deployment.feature.maintenance | N/A |
| [Encryption Key Rotation Support](encryption_key_rotation_support.md) | 1.2.0 | 1.0.3 | >= 3.8.0 | Any | Enterprise | NotSupported | False | --deployment.feature.encryption-rotation | N/A |
| [TLS Runtime Rotation Support](tls_runtime_rotation_support.md) | 1.1.0 | 1.0.4 | >= 3.8.0 | Any | Enterprise | Production | True | --deployment.feature.tls-rotation | N/A |
| [JWT Rotation Support](jwt_rotation_support.md) | 1.1.0 | 1.0.3 | >= 3.8.0 | Any | Enterprise | Production | True | --deployment.feature.jwt-rotation | N/A |
| [Operator Single Mode](operator_single_mode.md) | 1.0.4 | 1.0.4 | >= 3.8.0 | Any | Community, Enterprise | Production | False | --mode.single | Only 1 instance of Operator allowed in namespace when feature is enabled |
| [TLS SNI Support](tls_sni_support.md) | 1.0.3 | 1.0.3 | >= 3.8.0 | Any | Enterprise | Production | True | --deployment.feature.tls-sni | N/A |
| [ActiveFailover Support](activefailover_support.md) | 1.0.0 | 1.0.0 | < 3.12.0 | Any | Community, Enterprise | Production | True | --deployment.feature.active-failover | N/A |
| [Disabling of liveness probes](disabling_of_liveness_probes.md) | 0.3.11 | 0.3.10 | >= 3.8.0 | Any | Community, Enterprise | Production | True | N/A | N/A |
| [Pod Disruption Budgets](pod_disruption_budgets.md) | 0.3.11 | 0.3.10 | >= 3.8.0 | Any | Community, Enterprise | Production | True | N/A | N/A |
| [Prometheus Metrics Exporter](prometheus_metrics_exporter.md) | 0.3.11 | 0.3.10 | >= 3.8.0 | Any | Community, Enterprise | Production | True | N/A | Prometheus required |
| [Sidecar Containers](sidecar_containers.md) | 0.3.11 | 0.3.10 | >= 3.8.0 | Any | Community, Enterprise | Production | True | N/A | N/A |
| [Volume Claim Templates](volume_claim_templates.md) | 0.3.11 | 0.3.10 | >= 3.8.0 | Any | Community, Enterprise | Production | True | N/A | N/A |
| [Volume Resizing](volume_resizing.md) | 0.3.11 | 0.3.10 | >= 3.8.0 | Any | Community, Enterprise | Production | True | N/A | N/A |


## List of Enterprise Edition features

| Feature | Operator Version | Introduced | ArangoDB Version | Kubernetes Version | ArangoDB Edition | State | Enabled | Flag | Remarks |
|:--- |:--- |:--- |:--- |:--- |:--- |:--- |:--- |:--- |:--- |
| [AgencyCache](agencycache.md) | 1.2.30 | 1.2.30 | >= 3.8.0 | Any | Enterprise | Production | True | N/A | Enable Agency Cache mechanism in the Operator (Increase limit of the nodes) |
| [Member Maintenance Support](member_maintenance_support.md) | 1.2.25 | 1.2.16 | >= 3.8.0 | Any | Enterprise | Production | True | N/A | Enable Member Maintenance during planned restarts |
| [Rebalancer](rebalancer.md) | 1.2.15 | 1.2.5 | >= 3.8.0 | Any | Enterprise | Production | True | N/A | N/A |
| [TopologyAwareness](topologyawareness.md) | 1.2.4 | 1.2.4 | >= 3.8.0 | Any | Enterprise | Production | True | N/A | N/A |


