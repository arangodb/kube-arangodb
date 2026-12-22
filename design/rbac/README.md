# RBAC Authorization

> **Alpha Feature** - RBAC is currently in alpha (`v1alpha1`). APIs, CRD schemas,
> and behavior may change in future releases without notice.

The operator provides a policy-based Role-Based Access Control (RBAC) system
for authorizing requests to ArangoDB deployments. Authorization is enforced by
the gateway sidecar through Envoy's ext_authz filter and gRPC interceptors.

## Sections

- [Architecture](architecture.md) - Request flow, Envoy ext_authz, gRPC interceptor, plugin chain
- [Data Model](data_model.md) - Policies, Roles, user and group role bindings, and CRDs
- [Predefined Roles](predefined_roles.md) - The operator-managed role catalog, system roles, and lifecycle
- [Evaluation](evaluation.md) - Policy evaluation logic and configuration modes
- [API](api.md) - Management API, Integration API (identity, evaluate, refresh), proto definitions
- [Token Integration](token_integration.md) - ArangoPermissionToken reconciliation flow
- [Storage](storage.md) - ArangoDB collections, pooling, and sync

## File Inventory

### Proto Types (`pkg/sidecar/services/authorization/types/`)

| File | Type |
|---|---|
| `policy.proto` / `policy.go` | Policy, PolicyStatement |
| `role.proto` / `role.go` | Role (policies; `scope` is deprecated) |
| `user_role_binding.proto` / `user_role_binding.go` | UserRoleBinding (role + scope), used for user and group bindings |
| `binding_key.go` | `RoleBindingKey()` storage key of a binding, legacy key conversion |
| `context.proto` | Context (parameter map for requests) |
| `effect.proto` | Effect enum (Allow, Deny) |

### Sidecar API (`pkg/sidecar/services/authorization/`)

| File | Purpose |
|---|---|
| `definition/api.proto` | AuthorizationAPI service (policy/role/binding CRUD, validate, refresh) |
| `definition/pool.proto` | AuthorizationPoolService (streaming sync) |
| `impl.go` | Service wiring, poolers, health checks, refresh, legacy binding key migration |
| `impl_validate.go` | ValidateSelfPermission |
| `impl_api_policy.go` | Policy CRUD endpoints |
| `impl_api_roles.go` | Role CRUD endpoints |
| `impl_api_user_role_bindings.go` | UserRoleBinding CRUD endpoints |
| `impl_api_group_role_bindings.go` | GroupRoleBinding CRUD endpoints |
| `impl_client_policy.go` / `impl_client_role.go` / `impl_client_user_role_binding.go` / `impl_client_group_role_binding.go` | Pool streaming RPCs (`Get*` / `Pool*Changes`) |
| `client.go` | Server-side policy evaluation (direct pool) |
| `client/client.go` | Client-side streaming cache |
| `client/refresh.go` | Client-side on-demand snapshot refresh |
| `client/cache.go` | Cache and binding to `ScopedPolicy` resolution |
| `client/scope.go` | `ScopedPolicy`, `ScopedPolicies` |
| `client/evaluate.go` | `EvaluatePolicies()` |
| `client/policy.go` | Policy/Statement parsing and matching |

### Integration Services (`integrations/`)

| File | Purpose |
|---|---|
| `authentication/v1/definition/definition.proto` | AuthenticationV1 (identity, validate, login, logout, createToken) |
| `authentication/v1/implementation.go` | Authentication implementation |
| `authorization/v1/definition/definition.proto` | AuthorizationV1 (evaluate, evaluateMany, evaluateToken, evaluateTokenMany, refresh) |
| `authorization/v1/definition/request.proto` | Permission request/response messages |
| `authorization/v1/impl.go` | Authorization evaluation implementation |
| `authorization/v1/configuration.go` | ConfigurationType (`central`, `central-permissive`, `always`, `never`) and plugin chain |
| `authorization/v1/shared/authz.go` | Plugin interface |
| `authorization/v1/shared/superuser.go` | Superuser bypass |
| `authorization/v1/shared/permissive.go` | Permissive wrapper (errors and denies become Allow) |
| `authorization/v1/shared/always.go` / `never.go` | Bypass plugins |
| `authorization/v1/shared/cached.go` | Result-caching plugin wrapper (not part of the configured chain) |

### CRDs (`pkg/apis/permission/`)

| File | CRD |
|---|---|
| `definitions.go` | Resource names, labels and name prefixes for all permission CRDs |
| `predefined_roles.go` | Predefined role names, `ManagedPredefinedRoleName()`, `IsReservedRoleName()` |
| `system_roles.go` | System role names (`managed:system:`), `rbac:Pool*` actions |
| `v1alpha1/policy.go` / `policy_spec.go` / `policy_status.go` | ArangoPermissionPolicy |
| `v1alpha1/role.go` / `role_spec.go` / `role_status.go` | ArangoPermissionRole |
| `v1alpha1/token.go` / `token_spec.go` / `token_status.go` | ArangoPermissionToken |
| `v1alpha1/policy_role_binding.go` / `_spec.go` / `_status.go` | ArangoPermissionPolicyRoleBinding |
| `v1alpha1/role_user_binding.go` / `_spec.go` / `_status.go` | ArangoPermissionRoleUserBinding |
| `v1alpha1/role_group_binding.go` / `_spec.go` / `_status.go` | ArangoPermissionRoleGroupBinding |
| `v1alpha1/binding_ref.go` | `ArangoPermissionBindingRef`, `ArangoPermissionScope`, `ArangoPermissionScopedBindingRef` |
| `v1alpha1/register.go` | Type registration with Kubernetes scheme |
| `v1alpha1/conditions.go` | Condition type constants |
| `v1alpha1/zz_generated.deepcopy.go` | Generated DeepCopy methods |

### Handlers (`pkg/handlers/permission/`)

| Directory | Purpose |
|---|---|
| `policy/` | ArangoPermissionPolicy to sidecar policy |
| `role/` | ArangoPermissionRole to sidecar role, policies assembled from PolicyRoleBindings |
| `policy_role_binding/` | Resolves and validates the Policy and Role references |
| `role_user_binding/` | ArangoPermissionRoleUserBinding to sidecar user role binding |
| `role_group_binding/` | ArangoPermissionRoleGroupBinding to sidecar group role binding |
| `token/` | ArangoPermissionToken: user, JWT secret, managed policy/role, user role bindings |
| `webhooks/tokens/` | Pod mutation webhook that attaches a ready ArangoPermissionToken to a Pod |
| `shared/` | Sidecar client helpers |

### Predefined Roles (`pkg/deployment/reconcile/`)

| File | Purpose |
|---|---|
| `plan_builder_rbac.go` | Predefined and system role catalog, sync logic |
| `action_sync_rbac_permissions.go` | `SyncRBACPermissions` action |
| `plan_builder_high.go` | `createSyncRBACPermissionsPlan` |

### Spec Hashing (`pkg/apis/permission/v1alpha1/`)

Each spec type (`*Spec`) has a `Hash() string` method:
- Computed from semantic fields (deployment name, policy content, binding refs, etc.)
- Includes `Description` fields
- Used by handlers to set `SpecAccepted` condition with `UpdateWithHash`
- Tests wait for condition hash to match `Spec.Hash()` to confirm processing

### Feature Flags (`pkg/deployment/features/`)

| File | Feature |
|---|---|
| `rbac.go` | `rbac-enforced` feature flag |
| `sidecar.go` | `gateway-sidecar` and `central-services` feature flags |
