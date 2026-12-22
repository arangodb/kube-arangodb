# RBAC Architecture

## Request Flow

```
 HTTP Request
      |
      v
+----------+    CheckRequest    +----------------+
|  Envoy   | ----------------> | ext_authz      |
|  Gateway |                    | Handler Chain  |
+----------+                    +-------+--------+
                                        |
                                        v
                               +-----------------+
                               | gRPC Interceptor|
                               | (extract JWT)   |
                               +-------+---------+
                                        |
                                        v
                               +-----------------+
                               | Authorization   |
                               | Plugin          |
                               +-------+---------+
                                        |
                                        v
                               +-----------------+
                               | Policy          |
                               | Evaluation      |
                               +-----------------+
```

**Stage descriptions:**

1. **HTTP Request → Envoy Gateway** — At this stage: user identity is not yet validated. The raw HTTP request (with optional Bearer token or cookie) arrives at the Envoy proxy.
2. **Envoy → ext_authz Handler Chain** — At this stage: Envoy delegates the `CheckRequest` to the ext_authz service. The handler chain inspects headers and cookies but authentication is still in progress.
3. **gRPC Interceptor (extract JWT)** — At this stage: JWT is validated, user identity (username + groups) is extracted and attached to the gRPC context. Invalid tokens are rejected here.
4. **Authorization Plugin** — At this stage: the authenticated identity is known. The plugin chain performs the permission check against the configured mode (`central`, `central-permissive`, etc.).
5. **Policy Evaluation** — At this stage: all applicable policies are collected and evaluated. The final Allow/Deny decision is returned.

## Envoy ext_authz

HTTP requests hit the Envoy gateway, which sends a `CheckRequest` to the
ext_authz gRPC service. A handler chain processes the request through
authentication stages: bearer token, cookie, OpenID Connect, session handling,
and pass-mode configuration. Each route can override auth behavior via
`ExtAuthzPerRoute` context extensions.

Key files:
- `integrations/envoy/auth/v3/impl.go` - `Check()` RPC implementation
- `integrations/envoy/auth/v3/shared/handler.go` - `AuthHandler` interface
- `integrations/envoy/auth/v3/shared/factory.go` - Handler chain factory

## gRPC Interceptor

The interceptor validates the JWT token from the request metadata, extracts the
user identity (username + groups list), and attaches it to the gRPC context.
Subsequent service methods retrieve the identity via
`authenticator.GetIdentity(ctx)`.

Specifically the interceptor:
- **Modifies the gRPC context** - it attaches the extracted `Identity` (username
  and the JWT `groups` claim) to the context so downstream handlers can access it via
  `authenticator.GetIdentity(ctx)`.
- **Rejects invalid tokens** - requests with a malformed or expired JWT are
  immediately rejected with an `Unauthenticated` gRPC error. The request never
  reaches the authorization layer.
- **Handles missing tokens** - the sidecar wraps its authenticator in
  `authenticator.Required`, so a request without a token is rejected as
  `Unauthenticated`. In `central-permissive` mode it is first wrapped in
  `authenticator.Anonymous`, which admits such a request with the
  `system:anonymous` identity instead. The management API always rejects the
  anonymous identity.
- **Handles tokens without a user claim** - a valid token without a user claim
  (e.g. the operator's internal service-to-service JWT) produces an identity
  with a nil user, which is treated as a superuser and bypasses authorization
  checks.
- **Skips public methods** - gRPC health checks (`/grpc.health.v1.Health/`) and
  the AuthenticationV1 `Validate` method are served without authentication.

Key files:
- `pkg/util/svc/authenticator/interceptor.go` - Unary and stream interceptors
- `pkg/util/svc/authenticator/identity.go` - `Identity` struct with `EvaluatePermission()`
- `pkg/util/svc/authenticator/jwt.go` - JWT validation and identity extraction
- `pkg/util/svc/authenticator/anonymous.go` / `required.go` - Anonymous and required wrappers

## Authorization Plugin Chain

The plugin chain determines how authorization decisions are made:

1. **Superuser check** - Nil user (service accounts) always granted
2. **Plugin dispatch** - Routes to the configured plugin mode:
   - `central` - Strict policy evaluation
   - `central-permissive` - Wraps central; errors and denies become Allow (logged)
   - `always` / `never` - Bypass modes
3. **Policy evaluation** - Collects and evaluates the scoped policies of all
   bindings of the user and of the JWT groups (see [Evaluation](evaluation.md))

The chain is built in `Configuration.Plugin()`: `central` is
`SuperUser(client)` and `central-permissive` is `SuperUser(Permissive(client))`,
where `client` is the streaming cache of the authorization pool service.

Inside the authorization sidecar the management API is always authorized with
the strict evaluator in `central` and `central-permissive` mode
(`StrictPlugin()`): permissive mode never lets an unauthorized caller change
RBAC state. `ValidateSelfPermission` and the pool streams follow the configured
mode (`Plugin()`).

Key files:
- `integrations/authorization/v1/shared/authz.go` - `Plugin` interface
- `integrations/authorization/v1/shared/superuser.go` - Superuser bypass
- `integrations/authorization/v1/shared/permissive.go` - Permissive wrapper
- `integrations/authorization/v1/configuration.go` - Configuration types and chain
- `pkg/sidecar/services/authorization/impl.go` - `Plugin()` / `StrictPlugin()` of the sidecar

## Feature Flags

RBAC is controlled by two feature flags that determine the authorization mode
at runtime:

| Flag | Default | Effect |
|---|---|---|
| `central-services` | Disabled | Enables the central authorization service |
| `rbac-enforced` | Disabled | Switches from permissive to strict enforcement |

Feature flags are set as operator CLI arguments and are typically passed via Helm
values or the operator Deployment spec. For example:

```
--deployment.feature.central-services=true
--deployment.feature.rbac-enforced=true
```

See [enabling.md](../../docs/platform/rbac/enabling.md) for the full enablement procedure.

Both depend on `gateway-sidecar`. The mode passed to the authorization
integration as the `INTEGRATION_AUTHORIZATION_V1_TYPE` env var is resolved in
`pkg/integrations/sidecar/integration.authorization.v1.go`:

| `central-services` and gateway sidecar enabled (`GatewaySidecarEnabled` condition) | `rbac-enforced` | Mode |
|---|---|---|
| yes | enabled | `central` |
| yes | disabled | `central-permissive` |
| no | - | `always` |

The authorization sidecar of an authenticated deployment gets the same choice
(`central` or `central-permissive`, by `rbac-enforced`) as
`--sidecar.auth.mode` (`pkg/deployment/resources/internal_sidecar.go`).

Key files:
- `pkg/deployment/features/rbac.go` - `rbac-enforced` feature definition
- `pkg/deployment/features/sidecar.go` - `gateway-sidecar` and `central-services` feature definitions
- `pkg/integrations/sidecar/integration.authorization.v1.go` - Mode resolution
- `pkg/deployment/resources/internal_sidecar.go` - Sidecar args injection

## Propagation Delay

When bindings or policies are modified, changes propagate within the pooler
refresh interval (10 s by default); the streaming clients receive them on their
next long-poll (at most 15 s). Users do **not** need to re-login after a policy
or binding change: neither scopes nor roles are stored in the JWT, so existing
JWTs remain valid and the authorization data they map to is refreshed
server-side.

A caller that needs read-your-writes consistency can call the `refresh`
endpoints or set the `x-arangodb-authorization-refresh: true` request metadata
on an evaluation (see [API](api.md)).

## Degraded Mode Behavior

If the authorization sidecar becomes unreachable, the authorization integration
keeps evaluating against its last synchronized cache. Once a pool has not been
updated for more than a minute the integration is no longer ready, and its
`Evaluate*` endpoints return an error in **both** `central` and
`central-permissive` mode: the health gate in
`integrations/authorization/v1/impl.go` runs before the plugin chain, so the
Permissive wrapper does not turn this error into an Allow.

| Mode | Sidecar unreachable, cache younger than 1 min | Cache older than 1 min |
|---|---|---|
| `central` | Decisions from the stale cache | Error |
| `central-permissive` | Allow (denies are logged) | Error |

Internal service-to-service calls that carry a nil user (no identity claim in the
JWT) are allowed by the superuser check without consulting the policies, but on
the authorization integration they pass the same health gate first, so they fail
as well once the cache is older than a minute.
