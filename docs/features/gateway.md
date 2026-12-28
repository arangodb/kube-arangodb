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

## Access log

The gateway does not log the requests it handles by default. Set `spec.gateway.logs.access.enabled` on the ArangoDeployment to make it write one line per handled request to the standard output of the gateway container (`server`):

```yaml
spec:
  gateway:
    enabled: true
    logs:
      access:
        enabled: true
```

The default line, shown as the default value of `spec.gateway.logs.access.format` in the ArangoDeployment API reference, carries the request method, path (without the query string) and protocol, the response code, the response flags and code details, the upstream transport failure reason, the request and upstream durations, the number of upstream attempts, the upstream host and cluster, the requested authority and the downstream address. It is enough to tell why the gateway answered a request with an error, for example a `503` caused by a failed TLS handshake with the destination. No header values are logged.

Use `spec.gateway.logs.access.format` to set your own line, built from the [Envoy access log command operators](https://www.envoyproxy.io/docs/envoy/latest/configuration/observability/access_log/usage#command-operators). The Operator does not validate the format. The gateway rejects a configuration with an invalid format: a running gateway keeps serving its previous configuration, a starting one does not come up.

While the [`fips140`](./fips140.md) feature is enabled, the gateway always logs the requests, also without `spec.gateway.logs.access.enabled`. Each line starts with `security-event=` and the classifier of its security event: `arango-security-event-authentication` for the response code 401, `arango-security-event-violations` for 403 and `arango-security-event-api-calls` for all others. The query string of the request is not written to these lines, also if the format of `spec.gateway.logs.access.format` asks for it. See [How to collect security events](../how-to/security_events.md).

## Destination TLS

When a destination uses `https` (an `ArangoRoute` with `spec.destination.schema: https`, or the ArangoDB servers of a deployment with TLS), the gateway connects to it as a TLS client. By default it negotiates TLS 1.2 or TLS 1.3, whichever is the highest version the destination supports.

Use `spec.gateway.upstream.tls` on the ArangoDeployment to narrow the range. The setting applies to every `https` destination of the gateway. For example, to accept only TLS 1.3 destinations:

```yaml
spec:
  gateway:
    enabled: true
    upstream:
      tls:
        minVersion: TLSv1.3
```

`minVersion` and `maxVersion` accept `TLSv1.2` and `TLSv1.3`. A destination that supports no version of the range is answered with `503` by the gateway.

For the key exchange the gateway offers the elliptic curves `X25519`, `P-256`, `P-384` and `P-521`, in this order of preference. With TLS 1.2 this list also decides which ECDSA certificates are accepted: the curve of the destination's key needs to be one of them. Use `spec.gateway.upstream.tls.curves` to set your own list:

```yaml
spec:
  gateway:
    enabled: true
    upstream:
      tls:
        curves:
          - P-256
          - P-384
```

In FIPS 140 mode (the `fips140` feature of the Operator) the gateway offers only the NIST curves `P-256`, `P-384` and `P-521` by default, and an ArangoDeployment which lists another curve (`X25519`) is not accepted.

## Route authentication

The gateway validates the token of a request to an `ArangoRoute` when one is sent. With the default `authentication.type: optional` a request without a token is still forwarded to the destination, with `authentication.type: required` the gateway rejects it with `401`.

When RBAC is enforced (the `central-services` and `rbac-enforced` features) every request needs an identity to authorize, so the gateway treats every route with a destination as `required`, whatever its own `authentication.type` is. The built-in RBAC management route (`/_management`) is handled the same way. Redirect routes stay reachable without a token.
