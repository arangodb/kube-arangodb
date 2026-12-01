---
layout: page
title: Gateway
parent: List of all features
nav_order: 18
grand_parent: Resources
---

# Gateway

## Feature Description

Master switch that makes the operator's gateway extension available; the gateway is only actually provisioned for a deployment when both this feature is enabled (`IsGatewayEnabled` = `Gateway().Enabled() && spec.IsGatewayEnabled()`) and the deployment sets `spec.gateway.enabled`. When active, the operator manages a gateway server group that acts as a routed entrypoint to the deployment (by default using HTTP/2 to the ArangoDB upstream). Enabled by default.

**Why:** A managed gateway provides a single, operator-controlled access point for a deployment, which is a prerequisite for SNI routing, the gateway sidecar integration, and the ArangoPlatform.

**Benefits:** Lets the operator run and reconcile a gateway group for the deployment, forming the basis for advanced routing, authentication, and platform features; can be globally turned off via the flag.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.43`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.gateway` |
