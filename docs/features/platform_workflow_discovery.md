---
layout: page
title: Platform Workflow Discovery
parent: List of all features
nav_order: 3
grand_parent: Resources
---

# Platform Workflow Discovery

## Feature Description

When enabled (`--deployment.feature.platform-workflow-discovery`, on by default and dependent on `scheduler-v2-workflow`), a background discovery loop (every 2 minutes, in `pkg/handlers/platform/workflow/discovery.go`) scans each `ArangoDeployment` in the operator namespace for platform-service Helm releases, matched by label, and creates a chart-less `ArangoPlatformWorkflow` for every release not yet owned by one. Releases which a workflow installed or upgraded have the label `installation.platform.arangodb.com/managed-by: workflows` and are skipped. The injected `arangodb_platform` values section is stripped so the workflow carries only user-provided values, and the release is set in the status of the workflow, so the reconcile handler takes it over. If the status of an existing workflow misses its release, for example after a restart of the operator during the install, the workflow takes over the release with this label which was installed for its deployment and from its chart: the reconcile handler does it right away, the discovery also for a workflow which is not handled, for example because its chart is not ready. The discovery also sets the release of a workflow which it created (annotation `installation.platform.arangodb.com/discovered: "true"`). The labels which Helm keeps for itself (`name`, `owner`, `status`, `version`, `createdAt`, `modifiedAt`) are not copied to the workflow. A workflow does not take over an existing release in any other way: its configuration is not valid then (`cannot re-use a name that is still in use`), and removing it leaves the release in place. The same applies to a release which was replaced after the workflow took it over: the workflow is removed without uninstalling a release which is not managed for its deployment anymore.

**Why:** Platform services installed as Helm releases outside the workflow model would otherwise be unmanaged; the operator needs to bring pre-existing/externally-created releases under `ArangoPlatformWorkflow` management automatically.

**Benefits:** Existing platform Helm releases are adopted into the declarative `ArangoPlatformWorkflow` lifecycle without manual re-creation, giving consistent operator-driven reconciliation of all platform services.

| Property | Value |
|:--- |:--- |
| Operator version | `1.5.0`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Alpha |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.platform-workflow-discovery` |
| Dependencies | [SchedulerV2 Workflow Integration](schedulerv2_workflow_integration.md) |
