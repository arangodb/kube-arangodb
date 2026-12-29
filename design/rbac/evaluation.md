# RBAC Policy Evaluation

## Core Concepts

- **Policy** - A set of statements (effect + action patterns + resource patterns)
- **Role** - A named container of policy references
- **Binding** - Assigns a role to a user (user role binding) or to a group
  (group role binding) with a required **scope boundary**
- **Group** - A name carried in the JWT `groups` claim. A group grants nothing by
  itself; it grants the roles bound to it by group role bindings.
- **Scope** - An inline policy on a binding that acts as an intersection
  boundary. A permission is granted through a binding only when the scope
  allows it AND the role's policies allow it.

## Evaluation Algorithm

The evaluation follows a **deny-by-default** model over **bindings**.

1. Collect the bindings that apply to the request:
   - every user role binding of the request's user, and
   - every group role binding of each group in the request's JWT `groups` claim
     (passed to the evaluator as the request's `roles`).
2. Resolve each binding to a `ScopedPolicy`: the policies of the bound role and
   the binding's scope. Bindings without a scope, or whose role does not exist,
   are **skipped** - they do not contribute to the result.
3. Decide each `ScopedPolicy`. The decision is one of *explicit deny*, *allow*
   and *no match*:
   a. Evaluate the **scope** first. If the scope does not allow the
      action/resource - it does not match, or it denies it - the binding is
      *no match*: it is not considered for this request at all.
   b. Otherwise evaluate the role's **policies**:
      - If a statement matches the action/resource AND its effect is **Deny**,
        the binding is *explicit deny*.
      - Otherwise, if a statement matches AND its effect is **Allow**, the
        binding is *allow*.
      - Otherwise the binding is *no match*.
4. If **any** binding is *explicit deny*, return Deny with the message
   `Explicit deny`. This holds across all bindings of the subject, user and
   group bindings alike.
5. Otherwise, if **any** binding is *allow*, return Allow.
6. Otherwise, return Deny (implicit deny, message `Permission denied`).

All bindings are decided before an Allow is returned, so the result does not
depend on the order of the bindings (they are kept in a map).

The explicit deny and the implicit deny are both an `Effect_Deny` in the
response, they differ only in the message. Inside the evaluation they are kept
apart by a typed decision (`decision` in `evaluate.go`), not by the message.

> **Note:** A Deny has a different reach depending on where it is written. In
> the **policies** of a role it overrides every Allow of the subject, within
> the scope of the binding which carries it. In a **scope** it only disables
> its own binding for the requests it matches and never affects another
> binding.

> **Note:** Nobody who is evaluated is exempt. A subject with an allow-all
> binding, like the root user bound to `managed:predefined:super-admin`, loses
> the access a Deny in another of its user or group bindings takes away. Only
> the superuser - a request without a user and without groups, as sent by the
> operator and the servers - is not evaluated and always allowed.

The scope acts as an **intersection boundary**: an action is only allowed
through a binding when **both** the scope and the role's policies agree. A scope
cannot grant anything by itself.

### Statement Matching

A statement matches when both conditions are true:
- At least one action pattern matches the requested action
- At least one resource pattern matches the requested resource

Pattern matching supports colon-separated segments. For example, action
`rbac:ListRole` is split into `["rbac", "ListRole"]` and matched segment by
segment against the pattern (see [Data Model](data_model.md#action-format)).

Key files:
- `pkg/sidecar/services/authorization/client/evaluate.go` - `EvaluatePolicies()`, the internal `decision`
- `pkg/sidecar/services/authorization/client/scope.go` - `ScopedPolicy`, `ScopedPolicies` (map), `ScopedPolicy.Evaluate()`, `ScopedPolicies.Evaluate()` (combines the bindings)
- `pkg/sidecar/services/authorization/client/policy.go` - `Policy.Evaluate()`, `Statement.Evaluate()`

## Binding Resolution

Bindings are resolved in two places:

### Client-side (streaming cache)

Used by the authorization integration, which syncs the RBAC state from the
authorization sidecar's pool service over gRPC:

1. The `internalCache` maintains roles, policies, user role bindings and group
   role bindings.
2. `extractGroups(user, groups)` collects the user's bindings (key
   `RoleBindingKey(user, role)`) and the bindings of each group (key
   `RoleBindingKey(group, role)`), builds a `ScopedPolicy` per binding
   (skipping bindings with nil scope) and returns a `ScopedPolicies` map.

Key files:
- `pkg/sidecar/services/authorization/client/cache.go`
- `pkg/sidecar/services/authorization/client/client.go`

### Server-side (direct pool access)

Used by the authorization sidecar itself (e.g. to authorize management API calls):

1. `getUserGroups(user)` resolves the user's role bindings and
   `addGroupRoleBindings(groups, ...)` adds the bindings of the request's groups.
   Each binding becomes a `ScopedPolicy` (bindings with nil scope are skipped).

Key file:
- `pkg/sidecar/services/authorization/client.go`

## Binding Management APIs

The sidecar exposes APIs for managing user and group role bindings:

| API | Permission | Description |
|-----|-----------|-------------|
| `APIListUserRoleBindings` | `rbac:ListUserRoleBinding` | List the role bindings of a user |
| `APIAssignUserRole` | `rbac:AssignUserRole` | Bind a role to a user |
| `APIReplaceUserRoleScope` | `rbac:ReplaceUserRoleScope` | Replace the scope of a user's binding |
| `APIRemoveUserRole` | `rbac:RemoveUserRole` | Remove a role from a user |
| `APIListGroupRoleBindings` | `rbac:ListGroupRoleBinding` | List the role bindings of a group |
| `APIAssignGroupRole` | `rbac:AssignGroupRole` | Bind a role to a group |
| `APIReplaceGroupRoleScope` | `rbac:ReplaceGroupRoleScope` | Replace the scope of a group's binding |
| `APIRemoveGroupRole` | `rbac:RemoveGroupRole` | Remove a role from a group |

Key files:
- `pkg/sidecar/services/authorization/impl_api_user_role_bindings.go`
- `pkg/sidecar/services/authorization/impl_api_group_role_bindings.go`

## Configuration Modes

The authorization plugin mode is set per deployment:

| Mode | Behavior |
|---|---|
| `central` | Strict enforcement. Evaluation errors are returned to the caller. |
| `central-permissive` | Central, but errors and denies become Allow. Each decision is logged. |
| `always` | Always returns Allow. Used when central services are not enabled. |
| `never` | Always returns Deny. Locks out all access. |

The mode is configured per deployment via the `--sidecar.auth.mode` CLI flag on
the authorization sidecar container, and as `INTEGRATION_AUTHORIZATION_V1_TYPE`
for the authorization integration (see
[Architecture](architecture.md#feature-flags)). The value is determined by the
`rbac-enforced` feature flag:
- Enabled → `central` (strict)
- Disabled → `central-permissive` (permissive, default)

The authorization integration runs in `always` mode unless `central-services`
is enabled and the gateway sidecar is enabled for the deployment.

The management API of the sidecar, minting tokens and Meta calls that carry a
secret are always authorized strictly in `central` and `central-permissive` mode;
permissive mode applies to other evaluations and to the pool streams only.

The mode cannot be changed at runtime - changing it requires a pod restart
(the operator updates the sidecar container args and the pod is recreated).

> **Warning:** The default `central-permissive` mode should NOT be changed to
> `central` unless RBAC policies are properly configured and tested. Switching
> to strict enforcement without adequate policies in place will deny all
> non-superuser requests.

Key files:
- `pkg/deployment/resources/internal_sidecar.go`
- `pkg/integrations/sidecar/integration.authorization.v1.go`
- `integrations/authorization/v1/configuration.go`

### Superuser Bypass

Requests with no user are treated as superuser (operator-internal JWT) and
bypass policy evaluation entirely. The sidecar's own evaluator additionally
requires that the request carries no groups.

> **NOTE:** A nil user (superuser identity) comes from a valid JWT without a user
> claim, such as the operator's internal JWTs. Such tokens must be signed with
> the deployment's JWT secret, so they cannot be created from outside the system
> without access to that secret.

### Health Check Bypass

gRPC health check endpoints (`/grpc.health.v1.Health/`) and the
AuthenticationV1 `Validate` method are excluded from authentication, to allow
proxy upstream health checks, Kubernetes probes and token validation.

Key file:
- `pkg/util/svc/authenticator/interceptor.go`
