# RBAC Token Integration

## ArangoPermissionToken

The `ArangoPermissionToken` custom resource manages JWT tokens for accessing
ArangoDB deployments. It automates the creation of ArangoDB users, groups, and
signed JWT tokens.

## Token Spec

The token spec defines what the token grants access to:

- **`spec.deployment`** (required) — The ArangoDB deployment.
- **`spec.roles[]`** — List of `ArangoPermissionScopedBindingRef` entries. Each
  entry references a role (`name` of an `ArangoPermissionRole` CRD, or `direct`
  sidecar name, e.g. a predefined role) with a **required scope boundary**
  (`ArangoPermissionScope`). The scope can be an inline policy or a reference to
  an `ArangoPermissionPolicy` CRD. Resolved role references are tracked in
  `status.roles`.
- **`spec.policy`** — Optional inline `Policy` definition. When set, the operator
  reconciles it as a dedicated sidecar policy (`status.managedPolicy`) and a
  managed role (`status.role`) that references it.
- **`spec.scope`** — Boundary policy of the token user's binding to the managed role.
- **`spec.ttl`** — Token lifetime (default 1h, minimum 15m).

For fine-grained RBAC management, use the dedicated CRDs:

- **ArangoPermissionPolicy** — Define reusable policies
- **ArangoPermissionRole** — Define roles (policy containers)
- **ArangoPermissionPolicyRoleBinding** — Attach policies to roles
- **ArangoPermissionRoleUserBinding** — Assign roles to users with per-user scope
- **ArangoPermissionRoleGroupBinding** — Assign roles to groups with per-group scope

## Roles, Bindings and the JWT

The token's permissions are **not** carried in its JWT. The operator creates an
ArangoDB user for the token and binds roles to that user in the sidecar through
the UserRoleBinding API (`HandleUserGroupBindings`):

| Role | Scope of the binding |
|---|---|
| Each role resolved from `spec.roles` | The rendered `scope` of the entry |
| The managed role `managed:operator:<uid>` (when `spec.policy` is set) | The rendered `spec.scope` |
| `managed:system:rbac-sync` (every token) | Only the `rbac:Pool*` actions |

Missing bindings are created and bindings that are no longer desired are
removed. When the scope of an existing `spec.roles` entry or of `spec.scope`
changes, the scope of the existing binding is replaced with it. An entry
without a scope is bound with an empty scope, which grants nothing. Evaluation
then resolves the bindings of the token's user like those of any other user (see
[Evaluation](evaluation.md)).

### JWT Claims

The JWT contains:

- `id` — a random token ID
- the username (`status.user`)
- Standard claims: `iss`, `exp`, `iat`

The JWT does **not** contain roles, groups or scopes. They are stored
server-side as user role bindings, so adding or removing roles, and changing
the policies of a role, take effect without re-issuing the JWT.

## Scope as Permission Boundary

Every binding requires a scope. The scope acts as an **intersection boundary**:

1. **Policies** — The policies of the bound role define what permissions exist
2. **Scope** — A policy that limits what those policies can grant

A permission is granted through a binding only when **both** the policies allow
it AND the scope allows it. The scope cannot expand permissions — it can only
restrict them.

The `ArangoPermissionScope` type supports two forms:
- **Inline** — `scope.policy` with statements directly
- **Reference** — `scope.ref` naming an `ArangoPermissionPolicy` CRD

Exactly one must be set (mutually exclusive).

**A binding without a scope does not grant anything.** To grant unrestricted
access through a role's policies, set the scope to allow all
(`effect: allow, actions: ["*"], resources: ["*"]`).

## CRD vs Database Storage

The RBAC system uses two storage layers:

- **CRDs (Kubernetes)** define the declarative configuration: policies
  (`ArangoPermissionPolicy`), roles (`ArangoPermissionRole`), and their bindings
  (`ArangoPermissionPolicyRoleBinding`, `ArangoPermissionRoleUserBinding`,
  `ArangoPermissionRoleGroupBinding`). These are the source of truth for
  operator-managed RBAC objects.

- **ArangoDB collections** (`_policies`, `_roles`, `_user_role_bindings`,
  `_group_role_bindings`) are the
  runtime store used by the authorization sidecar for evaluation. The operator
  reconciles CRDs into these collections.

## Reconciliation Flow

The handler runs three sequential chains via `HandleP4`:

### Chain 1: HandleDeploymentConnection

1. **HandleArangoDBUser** — Creates an ArangoDB database user with a random
   password. Stores the user reference in `status.user`.

2. **HandleArangoSecret** — Creates a Kubernetes Secret and generates a signed
   JWT token containing the username from `status.user` and an expiration based
   on `spec.ttl`.

### Chain 2: HandleArangoDBPolicy

3. **HandleArangoDBPolicy** — No-op for direct policy resolution (removed).
   Inline policy via `spec.policy` is handled by `HandleManagedPolicy`.

### Chain 3: HandleDeploymentSidecarConnection

4. **HandleManagedPolicy** — If `spec.policy` is set, reconciles the inline
   policy into the sidecar and records the reference in `status.managedPolicy`.

5. **HandleArangoDBRole** — If `spec.policy` is set, creates the managed role in
   the sidecar (`managed:operator:<uid>`) that references the managed policy,
   and records it in `status.role`. Otherwise removes it.

6. **HandleTokenRoles** — Resolves `spec.roles` into `status.roles`: a `direct`
   reference as-is, an `ArangoPermissionRole` to its sidecar role (named after
   the CRD) once it is ready. A missing or not ready role stops the chain, so the
   token is not ready until every referenced role is.

7. **HandleUserGroupBindings** — Binds the resolved `spec.roles`, the managed
   role and `managed:system:rbac-sync` to the token's user with their scopes
   (see [Roles, Bindings and the JWT](#roles-bindings-and-the-jwt)), and removes
   bindings that are no longer desired. The scope of an existing binding is
   replaced when it differs from the desired one.

## JWT Regeneration

The JWT is regenerated when the hash stored on the secret changes or the token
reaches its refresh time. The hash is computed from:
- Username
- Signing secret hash
- TTL

Roles and scopes are not part of the hash: they are not in the JWT, so changing
them does not regenerate the token.

## Pod Integration

The `webhooks/tokens` Pod mutation webhook attaches a ready
ArangoPermissionToken of the same deployment to a Pod. It rejects the Pod when
the token does not exist, is not ready, or belongs to another deployment.

## Spec Hashing

Every permission CRD spec type exposes a `Hash()` method that computes a
deterministic SHA256 from its semantic fields. Named list types
(`ArangoPermissionScopedBindingRefList`, `ArangoPermissionBindingRefList`) also
expose `Hash()` for consistent hashing of collections.

After successful spec validation, the handler sets the `SpecAccepted` condition
with the hash via `UpdateWithHash`. This allows:

- **Change detection** — the operator only re-reconciles when the spec hash
  changes
- **Test observability** — tests wait for `SpecAccepted` condition hash to
  match `Spec.Hash()` to confirm the operator processed an update

## Finalizers

The token handler registers finalizers for cleanup:
- `FinalizerArangoPermissionUser` — Deletes the ArangoDB user
- `FinalizerArangoPermissionRole` — Deletes the managed role from the sidecar
- `FinalizerArangoPermissionPolicy` — Deletes the managed policy from the sidecar

## Key Files

- `pkg/apis/permission/v1alpha1/token_spec.go` — Token spec (deployment, roles, ttl, policy, scope)
- `pkg/apis/permission/v1alpha1/binding_ref.go` — `ArangoPermissionScopedBindingRef`, `ArangoPermissionScope`, list types with `Hash()`
- `pkg/handlers/permission/token/handler.go` — Main handler, JWT generation
- `pkg/handlers/permission/token/handler_role.go` — Managed role CRUD in the sidecar, scope rendering
- `pkg/handlers/permission/token/handler_user_groups.go` — User role bindings of the token user
- `pkg/handlers/permission/webhooks/tokens/handler.go` — Pod mutation webhook
- `pkg/handlers/permission/token/handler_managed_policy.go` — Inline policy reconciliation
