---
layout: page
title: Hibernate
parent: List of all features
nav_order: 59
grand_parent: Resources
---

# Hibernate

## Feature Description

When enabled (`--deployment.feature.hibernate`), the operator honors `spec.hibernate` on an `ArangoDeployment`. Setting `spec.hibernate: true` parks the whole deployment without deleting any data: all PVCs and secrets are left untouched, the cluster is put into maintenance mode, every ArangoDB member is shut down group by group into a new `Hibernated` member phase, and the deployment's platform Services and Workflows are forced into their hibernated form. Setting `spec.hibernate` back to `false` wakes everything up again.

Hibernation is driven by a dedicated plan builder (`createHibernatePlan` in `pkg/deployment/reconcile/plan_builder_hibernate.go`):

- **Hibernate** (`spec.hibernate: true`): maintenance mode is enabled first (cluster mode only), then members are shut down in reverse startup order (gateways, sync, coordinators, dbservers, single, agents last — so the agency is stopped last), one server group per reconcile round, each member moving to the `Hibernated` phase. Once every member is hibernated the plan is idle, so no other (JWT/TLS/rotate/scale) actions run while the deployment is parked.
- **Dehibernate** (`spec.hibernate: false`): members are woken up in forward startup order (agents first), one group per round, and maintenance mode is disabled once no member remains hibernated. A hibernated member whose pod is gone is treated as intentionally down, not failed, so it is not recreated until it is dehibernated.

The deployment-level switch also overrides the deployment's platform Services and Workflows: while the parent `ArangoDeployment` is hibernating, each child `ArangoPlatformService` / `ArangoPlatformWorkflow` is forced into its hibernated form regardless of its own `spec.hibernate`, without the operator writing to the child specs.

**Why:** Users want to park a deployment to save compute without losing its data, then bring it back later exactly as it was.

**Benefits:**
- Stops all compute for a deployment while keeping its data (PVCs/secrets) intact.
- Graceful, dependency-ordered shutdown and wake-up (agency stopped last, started first), with maintenance mode preventing the agency from acting on the down members.
- A single switch also hibernates the deployment's platform Services and Workflows.
- Enabled by default; disable with `--deployment.feature.hibernate=false`.

| Property | Value |
|:--- |:--- |
| Operator version | `1.5.0`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.hibernate` |
