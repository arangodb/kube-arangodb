---
layout: page
title: Core RBAC (rbac-coredb)
parent: List of all features
grand_parent: Resources
nav_order: 57
---

# Core RBAC (rbac-coredb)

## Feature Description

Extends ArangoPlatform RBAC enforcement down into the ArangoDB **database core**. When enabled, the operator points the serving member's `arangod` at the local authorization integration sidecar with `--server.external-rbac-service=http://127.0.0.1:<port>`, so normal database operations are authorized through the same RBAC policies, not just the platform and management API.

**Why:** By default RBAC only guards the platform services and the management API (`/_management/permissions/*`); the ArangoDB core still serves database requests without consulting platform RBAC. This feature closes that gap.

**Benefits:**
- End-to-end RBAC: direct database access is evaluated against the same roles, policies, and bindings.
- Re-uses the in-pod sidecar over loopback, so no extra network hop or external service is required.

| Property | Value |
|:--- |:--- |
| Operator version | `1.4.5`+ |
| ArangoDB version | `>= 3.12.0` |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Alpha |
| Enabled by default | No |
| Feature flag | `--deployment.feature.rbac-coredb` |
| Dependencies | [Enforced RBAC](enforced_rbac.md), [Central Services](central_services.md) |

See [Enabling RBAC](../platform/rbac/enabling.md) for the full rollout guide.
