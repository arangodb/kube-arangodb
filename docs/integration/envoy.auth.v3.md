---
layout: page
title: Integration Sidecar Envoy Auth V3
grand_parent: ArangoDBPlatform
parent: Integration Sidecars
---

# Envoy Auth V3

Definitions:

- [Envoy external authorization service (`envoy.service.auth.v3.Authorization`)](https://www.envoyproxy.io/docs/envoy/latest/api-v3/service/auth/v3/external_auth.proto)

The external authorization (ext_authz) service the gateway (Envoy) calls for every request on an
[ArangoRoute](../api/ArangoRoute.V1Beta1.md) that requires authentication. It validates the caller's credentials
and forwards the authenticated identity to the upstream.

Supported credentials and extensions:

- JWT in the `Authorization: bearer` header (`--integration.envoy.auth.v3.extensions.jwt`, enabled by default).
- JWT in the session cookie (`--integration.envoy.auth.v3.extensions.cookie.jwt`, enabled by default).
- SSO login through OpenID or an AWS ALB (`--integration.envoy.auth.v3.auth.enabled`, `--integration.envoy.auth.v3.auth.type`,
  `--integration.envoy.auth.v3.auth.path`); see [OpenID SSO](../platform.sso.openid.md) and [ALB SSO](../platform.sso.alb.md).
- Creation of missing ArangoDB users on first login (`--integration.envoy.auth.v3.extensions.users.create`, disabled by default).

The pass mode of a route (`spec.destination.authentication.passMode`) decides which credentials the upstream
receives: `pass` forwards the caller's credentials, `override` (default) replaces them with a token for the
authenticated user, and `remove` strips them.

The gateway of the deployment uses it. It can also be enabled in the integration sidecar of a Pod:

```yaml
metadata:
  labels:
    profiles.arangodb.com/deployment: << deployment name >>
    integration.profiles.arangodb.com/envoy: v3
```

Flags:

| Flag | Description |
|---|---|
| `--integration.envoy.auth.v3` | Enable the service |
| `--integration.envoy.auth.v3.enabled` | Enable the authentication extension (default `true`) |
| `--integration.envoy.auth.v3.extensions.jwt` | Accept bearer JWTs (default `true`) |
| `--integration.envoy.auth.v3.extensions.cookie.jwt` | Accept JWTs from the session cookie (default `true`) |
| `--integration.envoy.auth.v3.extensions.users.create` | Create missing users on login (default `false`) |
| `--integration.envoy.auth.v3.auth.enabled` | Enable SSO (default `false`) |
| `--integration.envoy.auth.v3.auth.type` | SSO type, `OpenID` (default) or `ALB` |
| `--integration.envoy.auth.v3.auth.path` | Path of the SSO configuration file |

Like every integration service, it also has the `.internal` and `.external` flags that enable it on the internal and the external listener of the integration sidecar.
