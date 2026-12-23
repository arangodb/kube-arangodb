---
layout: page
title: Integration Sidecar Scheduler V1
grand_parent: ArangoDBPlatform
parent: Integration Sidecars
---

# Scheduler V1

Definitions:

- [Service](https://github.com/arangodb/kube-arangodb/blob/1.4.9/integrations/scheduler/v1/definition/definition.proto)

Creates and manages workloads through the [Scheduler resources](../arango-scheduler-resources.md)
(`ArangoSchedulerBatchJob`, `ArangoSchedulerCronJob`, `ArangoSchedulerDeployment`), so the
[ArangoProfiles](../arango-profile-resource.md) are applied to them.

| Calls | Resource |
|---|---|
| `CreateBatchJob`, `GetBatchJob`, `ListBatchJob`, `DeleteBatchJob` | `ArangoSchedulerBatchJob` |
| `CreateCronJob`, `GetCronJob`, `UpdateCronJob`, `ListCronJob`, `DeleteCronJob` | `ArangoSchedulerCronJob` |
| `CreateDeployment`, `GetDeployment`, `UpdateDeployment`, `ListDeployment`, `DeleteDeployment` | `ArangoSchedulerDeployment` |

The resources are created in the namespace of `--integration.scheduler.v1.namespace`. With
`--integration.scheduler.v1.verify-access` (default) the service checks on start that it can access the CRDs.

Flags:

| Flag | Description |
|---|---|
| `--integration.scheduler.v1` | Enable the service |
| `--integration.scheduler.v1.namespace` | Kubernetes namespace of the resources (default `default`) |
| `--integration.scheduler.v1.verify-access` | Verify access to the CRDs on start (default `true`) |

Like every integration service, it also has the `.internal` and `.external` flags that enable it on the internal and the external listener of the integration sidecar.
