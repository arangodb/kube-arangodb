---
layout: page
title: Integration Sidecar Link V1
grand_parent: ArangoDBPlatform
parent: Integration Sidecars
---

# Link V1

Definitions:

- [External service](https://github.com/arangodb/kube-arangodb/blob/1.4.9/integrations/link/v1/definition/external.proto)
- [Internal service](https://github.com/arangodb/kube-arangodb/blob/1.4.9/integrations/link/v1/definition/internal.proto)

The API of a platform [Link](../platform/links.md) (`ArangoPlatformLink`): it queues jobs for the link and lets the
link worker pick them up and report back.

External calls (from clients, through the gateway route of the link):

| Call | Description |
|---|---|
| `CreateJob` | Queue a new job |
| `GetJob` / `ListJobs` | Read jobs and their status |
| `CancelJob` | Cancel a job |
| `GetInfo` | Information reported by the link worker |

Internal calls (from the link worker, on the loopback listener only):

| Call | Description |
|---|---|
| `PickUpJob` | Take the next queued job |
| `GetJob` / `UpdateJobStatus` | Read and update a job |
| `UploadFile` / `BatchUploadFiles` | Upload job results |
| `UpdateInfo` | Publish the link information |

With `--integration.link.v1.rbac` every external call is authorized through [Authorization V1](authorization.v1.md)
as the action `link:<Call>` on the link id. See [Building a Link](../platform/links/building.md).

Flags:

| Flag | Description |
|---|---|
| `--integration.link.v1` | Enable the service |
| `--integration.link.v1.connector-id` | UUID of the link |
| `--integration.link.v1.rbac` | Authorize the external calls through Authorization V1 |

Like every integration service, it also has the `.internal` and `.external` flags that enable it on the internal and the external listener of the integration sidecar.
