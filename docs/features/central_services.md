---
layout: page
title: Central Services
parent: List of all features
nav_order: 7
grand_parent: Resources
---

# Central Services

## Feature Description

When enabled (`--deployment.feature.central-services`, Enterprise, requires the gateway/`gateway-sidecar` integration), the operator turns on the central ArangoPlatform authorization service in the integration sidecar: `createInternalSidecarArgs` passes `--central true` to the serving member's sidecar, and the authorization v1 integration advertises a central configuration type (`INTEGRATION_AUTHORIZATION_V1_TYPE` = Central/CentralPermissive) once the gateway sidecar condition is true (`pkg/deployment/resources/internal_sidecar.go`, `pkg/integrations/sidecar/integration.authorization.v1.go`).

**Why:** Platform RBAC/authorization needs a central evaluation point shared across members rather than per-node ad-hoc checks, provided through the integration sidecar.

**Benefits:** Provides the centralized authorization service that ArangoPlatform RBAC builds on; it is the prerequisite dependency for enforcing RBAC (`rbac-enforced`).

| Property | Value |
|:--- |:--- |
| Operator version | `1.4.4`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Enterprise |
| State | Production (since 1.5.0) |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.central-services` |
| Dependencies | [Gateway Sidecar](gateway_sidecar.md) |
