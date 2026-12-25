---
layout: page
title: SchedulerV2 Workflow Integration
parent: List of all features
nav_order: 5
grand_parent: Resources
---

# SchedulerV2 Workflow Integration

## Feature Description

When enabled (`--deployment.feature.scheduler-v2-workflow`), the SchedulerV2 integration manages platform services by creating and reconciling `ArangoPlatformWorkflow` custom resources instead of invoking Helm directly; the operator propagates the flag to the scheduler-v2 integration sidecar as an env var (`pkg/integrations/sidecar/integration.scheduler.v2.go`) so the sidecar routes through the workflow CRD.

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
