---
layout: page
title: SchedulerV2 Workflow Integration
parent: List of all features
nav_order: 5
grand_parent: Resources
---

# SchedulerV2 Workflow Integration

## Feature Description

When enabled (`--deployment.feature.scheduler-v2-workflow`), the SchedulerV2 integration manages platform services by creating and reconciling `ArangoPlatformWorkflow` custom resources instead of invoking Helm directly; the operator propagates the flag to the scheduler-v2 integration sidecar as an env var (`pkg/integrations/sidecar/integration.scheduler.v2.go`) so the sidecar routes through the workflow CRD. The feature is enabled by default, so the operator also passes it as disabled if it is disabled there, and the sidecar calls Helm directly then.

**Why:** Calling Helm directly from the integration is imperative and opaque to Kubernetes; routing through an `ArangoPlatformWorkflow` resource makes the intended release state a first-class, reconciled object.

**Benefits:** Declarative, operator-reconciled management of platform-service releases (observable, retryable, and owned as Kubernetes objects) in place of ad-hoc direct Helm calls. It is also the prerequisite for `platform-workflow-discovery`.

| Property | Value |
|:--- |:--- |
| Operator version | `1.5.0`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.scheduler-v2-workflow` |

## Calls which read Helm directly

`StatusObjects` and `Test` do not use the `ArangoPlatformWorkflow` resources, also when the feature is enabled. They read, or test, the Helm release with the name of the request, so their answers can differ from the ones of `Status` and `List`:

- A release which the operator did not install yet is not found by them (`StatusObjects` returns `NotFound`, `Test` fails), while `Status` and `List` return it as pending install.
- They are not limited to the releases of the deployment of the sidecar, as `Status`, `List` and `Uninstall` are.
- The labels they return are the ones of the Helm release, which the operator sets, and not the labels of the requests, which are kept on the workflow.
- The ServiceAccount of the sidecar needs the permissions to read the Helm releases, and for `StatusObjects` also their resources, which the other calls do not need with the feature enabled.
