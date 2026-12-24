---
layout: page
title: Enforced RBAC
parent: List of all features
nav_order: 8
grand_parent: Resources
---

# Enforced RBAC

## Feature Description

When enabled (`--deployment.feature.rbac-enforced`, Enterprise, enabled by default since 1.5.0, depends on the gateway integration and takes effect once `central-services` is enabled), ArangoPlatform RBAC authorization is enforced: the authorization sidecar is configured in `Central` mode rather than `CentralPermissive`. In code, `--sidecar.auth.mode` and `INTEGRATION_AUTHORIZATION_V1_TYPE` are set to the central (enforcing) type when enabled, otherwise to the central-permissive type (`pkg/deployment/resources/internal_sidecar.go`, `pkg/integrations/sidecar/integration.authorization.v1.go`). In permissive mode policies are still evaluated and denials logged, but requests are not blocked.

**Why:** Operators need to roll out RBAC policies safely — observing what *would* be denied before actually blocking traffic — and then flip to true enforcement once policies are validated.

**Benefits:**
- Toggle between observe-only (permissive) and blocking (enforced) RBAC without changing policies.
- Safe, staged rollout of platform authorization with denials visible in logs before enforcement is turned on.

| Property | Value |
|:--- |:--- |
| Operator version | `1.4.4`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Enterprise |
| State | Production (since 1.5.0) |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.rbac-enforced` |
| Dependencies | [Gateway Sidecar](gateway_sidecar.md) |
