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

## Listen address

The gateway listens on port `8529` of the IPv6 wildcard address (`::`) with IPv4 compatibility enabled. It is a single dual-stack socket which accepts both IPv6 and IPv4 connections, so the gateway is reachable in IPv4, IPv6 and dual-stack clusters.

On nodes without IPv6 support an IPv6 socket cannot be created and the gateway fails to start. For such clusters set `spec.disableIPv6` on the ArangoDeployment, the same setting the ArangoDB servers use for their own listen address: the gateway then listens on the IPv4 wildcard address (`0.0.0.0`) only.

## Route authentication

The gateway validates the token of a request to an `ArangoRoute` when one is sent. With the default `authentication.type: optional` a request without a token is still forwarded to the destination, with `authentication.type: required` the gateway rejects it with `401`.

When RBAC is enforced (the `central-services` and `rbac-enforced` features) every request needs an identity to authorize, so the gateway treats every route with a destination as `required`, whatever its own `authentication.type` is. The built-in RBAC management route (`/_management`) is handled the same way. Redirect routes stay reachable without a token.
