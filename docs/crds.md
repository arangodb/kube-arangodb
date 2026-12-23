---
layout: page
has_children: true
title: Custom resources overview
nav_order: 1
has_toc: false
parent: Resources
---

# Custom resources overview

Main CRDs:
- [ArangoDeployment](deployment-resource-reference.md)
- [ArangoLocalStorage](storage-resource.md)
- [Backup](backup-resource.md)
- [BackupPolicy](backuppolicy-resource.md)

All CRDs managed by the Operator, with the guide that describes them. The field reference of every
version is in the [CRD reference](api/README.md).

| Kind | API group | Guide |
|:--- |:--- |:--- |
| ArangoDeployment | `database.arangodb.com` | [ArangoDeployment](deployment-resource-reference.md) |
| ArangoMember | `database.arangodb.com` | Managed by the Operator, one per deployment member ([Scaling](scaling.md)) |
| ArangoTask | `database.arangodb.com` | Managed by the Operator |
| ArangoClusterSynchronization | `database.arangodb.com` | Managed by the Operator |
| ArangoBackup | `backup.arangodb.com` | [ArangoBackup](backup-resource.md) |
| ArangoBackupPolicy | `backup.arangodb.com` | [ArangoBackupPolicy](backuppolicy-resource.md) |
| ArangoLocalStorage | `storage.arangodb.com` | [ArangoLocalStorage](storage-resource.md) |
| ArangoRoute | `networking.arangodb.com` | [Gateway](features/gateway.md), [Links](platform/links/crd.md) |
| ArangoProfile | `scheduler.arangodb.com` | [ArangoProfile](arango-profile-resource.md) |
| ArangoSchedulerPod, ArangoSchedulerDeployment, ArangoSchedulerBatchJob, ArangoSchedulerCronJob | `scheduler.arangodb.com` | [Scheduler resources](arango-scheduler-resources.md) |
| ArangoPlatformChart | `platform.arangodb.com` | [ArangoPlatformChart](arango-platform-chart-resource.md) |
| ArangoPlatformService | `platform.arangodb.com` | [ArangoPlatform](platform.md), [Developer guide](platform/developer-guide.md) |
| ArangoPlatformStorage | `platform.arangodb.com` | [Platform storage](platform/storage.md) |
| ArangoPlatformLink | `platform.arangodb.com` | [Links](platform/links.md) |
| ArangoPlatformWorkflow | `platform.arangodb.com` | [Developer guide](platform/developer-guide.md), [Platform Workflow Discovery](features/platform_workflow_discovery.md) |
| ArangoPermissionPolicy, ArangoPermissionRole, ArangoPermissionPolicyRoleBinding, ArangoPermissionRoleUserBinding, ArangoPermissionRoleGroupBinding, ArangoPermissionToken | `permission.arangodb.com` | [RBAC](platform.rbac.md) |

Operator manages the CustomResources based on CustomResourceDefinitions installed in your cluster.

There are different options how CustomResourceDefinitions can be created.

**Deprecated options:**
- Install CRDs directly from `manifests` folder.
- Install `kube-arangodb-crd` helm chart before installing `kube-arangodb` chart.
- Install CRDs using kustomize `all` or `crd` manifests.

**Recommended:**
Use `kube-arangodb` Helm chart.
If you've chosen not to install CRDs automatically (`--skip-crds`), the operator will try to install CRDs automatically.
Make sure that ServiceAccount for operator has permissions to `create` CustomResourceDefinitions.

To disable the automatic creation of CRDs, set `enableCRDManagement=false` template parameter, e.g.:
```shell
helm install --generate-name https://github.com/arangodb/kube-arangodb/releases/download/$VER/kube-arangodb-$VER.tgz --set "operator.enableCRDManagement=false"
```

## Schema validation

Starting with v1.2.36, the [schema validation](https://kubernetes.io/docs/tasks/extend-kubernetes/custom-resources/custom-resource-definitions/#validation) is supported for all CRDs.

Schema validation can be enabled only on cluster with no CRDs installed or by upgrading your CR from one CRD version to another.

To enable creation of CRD with validation schema, pass additional args to operator command line, e.g.:
```
--crd.validation-schema=arangobackuppolicies.backup.arangodb.com=true --crd.validation-schema=arangodeployments.database.arangodb.com=false
```
