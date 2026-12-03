---
layout: page
title: Gateway Sidecar
parent: List of all features
nav_order: 14
grand_parent: Resources
---

# Gateway Sidecar

## Feature Description

Enables the Gateway (Envoy) sidecar integration for the deployment, injecting an operator-managed gateway sidecar whose dynamic configuration is pushed by the operator over an ADS/control channel. It requires the ArangoDB image to support the integration and the deployment's gateway to be enabled, and it depends on the `JWT Rotation`, `JWT Asymmetric Key`, and `Gateway` features. This is an Enterprise feature, disabled by default.

**Why:** Advanced gateway behavior (centrally managed routing, authentication integration, and central services) needs a managed in-Pod proxy that the operator can configure and keep in sync, rather than a statically configured endpoint.

**Benefits:** Provides an operator-controlled gateway sidecar with dynamically pushed configuration, enabling richer authentication and routing integration and serving as the foundation for Central Services.

| Property | Value |
|:--- |:--- |
| Operator version | `1.4.2`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Enterprise |
| State | Production |
| Enabled by default | No |
| Feature flag | `--deployment.feature.gateway-sidecar` |
| Dependencies | [JWT Rotation Support](jwt_rotation_support.md), [JWT Asymmetric Key](jwt_asymmetric_key.md), [Gateway](gateway.md) |
