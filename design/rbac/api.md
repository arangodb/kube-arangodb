# RBAC API

The RBAC system exposes two API surfaces: the **management API** (for managing
policies, roles, and bindings) and the **integration API** (for authentication
and permission evaluation).

## Management API

Exposed by the authorization sidecar under the `/_management/permissions/` prefix.
All endpoints except `validate` require an authenticated identity (the
anonymous identity is rejected) and the appropriate RBAC permission. In
`central` and `central-permissive` mode the permission is always checked
strictly. Paths below are shown as full paths including the prefix.

### Permission Validation

| Method | Path | Description |
|---|---|---|
| `POST` | `/_management/permissions/validate` | Validate the caller's own permission for an action/resource |

Request body: `AuthorizationAPIValidateSelfRequest { action, resource }`
Response body: `AuthorizationAPIValidateResponse { message, effect }`

Implementation: `pkg/sidecar/services/authorization/impl_validate.go`
- Extracts identity from gRPC context via `authenticator.GetIdentity(ctx)`
- Calls `EvaluatePermission()` on the identity with the configured plugin
- No RBAC permission required (self-check only)

### Policy Management

| Method | Path | RBAC Action | Purpose |
|---|---|---|---|
| `GET` | `/_management/permissions/policy` | `rbac:ListPolicy` | List policy names |
| `GET` | `/_management/permissions/policy/{name}` | `rbac:GetPolicy` | Get a single policy by name |
| `POST` | `/_management/permissions/policy/{name}` | `rbac:CreatePolicy` | Create a new policy |
| `PUT` | `/_management/permissions/policy/{name}` | `rbac:UpdatePolicy` | Update an existing policy |
| `DELETE` | `/_management/permissions/policy/{name}` | `rbac:DeletePolicy` | Delete a policy |

Request (GET list): `shared.OffsetRequest` (pagination)
Request body (POST/PUT): `AuthorizationAPIPolicyRequest { name, item }` where `item` is a `types.Policy` (`{ statements[]: { effect, actions[], resources[], description }, description }`)
Response body (GET single, POST/PUT): `AuthorizationAPIPolicyResponse { name, index, item }`
Response body (GET list): `AuthorizationAPIListResponse { names[] }`
Response body (DELETE): `AuthorizationAPIPolicyResponse { name, index }` (HTTP 200; `item` is not populated on delete)

Implementation: `pkg/sidecar/services/authorization/impl_api_policy.go`

### Role Management

| Method | Path | RBAC Action | Purpose |
|---|---|---|---|
| `GET` | `/_management/permissions/role` | `rbac:ListRole` | List role names |
| `GET` | `/_management/permissions/role/{name}` | `rbac:GetRole` | Get a single role by name |
| `POST` | `/_management/permissions/role/{name}` | `rbac:CreateRole` | Create a new role |
| `PUT` | `/_management/permissions/role/{name}` | `rbac:UpdateRole` | Update an existing role |
| `DELETE` | `/_management/permissions/role/{name}` | `rbac:DeleteRole` | Delete a role |

Request (GET list): `shared.OffsetRequest` (pagination)
Request body (POST/PUT): `AuthorizationAPIRoleRequest { name, item }` where `item` is a `types.Role` (`{ policies[], description }`; `scope` is deprecated)
Response body (GET single, POST/PUT): `AuthorizationAPIRoleResponse { name, index, item }`
Response body (GET list): `AuthorizationAPIListResponse { names[] }`
Response body (DELETE): `AuthorizationAPIRoleResponse { name, index }` (HTTP 200; `item` is not populated on delete)

Implementation: `pkg/sidecar/services/authorization/impl_api_roles.go`

### User Role Binding Management

| Method | Path | RBAC Action | Purpose |
|---|---|---|---|
| `GET` | `/_management/permissions/user/{user}/role` | `rbac:ListUserRoleBinding` | List all role bindings for a user |
| `POST` | `/_management/permissions/user/{user}/role/{role}` | `rbac:AssignUserRole` | Assign a role to a user |
| `DELETE` | `/_management/permissions/user/{user}/role/{role}` | `rbac:RemoveUserRole` | Remove a role from a user |
| `PUT` | `/_management/permissions/user/{user}/role/{role}` | `rbac:ReplaceUserRoleScope` | Replace the scope of a user's role binding |

Request body (POST/PUT): `AuthorizationAPIUserRoleBindingRequest { user, role, scope }` (`scope` is required)
Response body (GET list): `AuthorizationAPIUserRoleBindingListResponse { bindings[] }` where each binding contains `{ role, scope }`
Response body (POST/PUT): `AuthorizationAPIUserRoleBindingResponse { user, role, scope, index }`
Response body (DELETE): `AuthorizationAPIUserRoleBindingResponse { user, role, index }` (HTTP 200; `scope` is not populated on delete)

Implementation: `pkg/sidecar/services/authorization/impl_api_user_role_bindings.go`

### Group Role Binding Management

| Method | Path | RBAC Action | Purpose |
|---|---|---|---|
| `GET` | `/_management/permissions/group/{group}/role` | `rbac:ListGroupRoleBinding` | List all role bindings for a group |
| `POST` | `/_management/permissions/group/{group}/role/{role}` | `rbac:AssignGroupRole` | Assign a role to a group |
| `DELETE` | `/_management/permissions/group/{group}/role/{role}` | `rbac:RemoveGroupRole` | Remove a role from a group |
| `PUT` | `/_management/permissions/group/{group}/role/{role}` | `rbac:ReplaceGroupRoleScope` | Replace the scope of a group's role binding |

Request body (POST/PUT): `AuthorizationAPIGroupRoleBindingRequest { group, role, scope }` (`scope` is required)
Response body (GET list): `AuthorizationAPIGroupRoleBindingListResponse { bindings[] }` where each binding contains `{ role, scope }`
Response body (POST/PUT): `AuthorizationAPIGroupRoleBindingResponse { group, role, scope, index }`
Response body (DELETE): `AuthorizationAPIGroupRoleBindingResponse { group, role, index }` (HTTP 200)

Implementation: `pkg/sidecar/services/authorization/impl_api_group_role_bindings.go`

User and group bindings are stored in separate collections, keyed as
`<len(subject)>:<subject>:<role>` (`types.RoleBindingKey`). See
[Storage](storage.md#role-binding-key-format).

### Refresh

| Method | Path | RBAC Action | Purpose |
|---|---|---|---|
| `POST` | `/_management/permissions/refresh` | `rbac:Refresh` | Re-read all pools from the database |

## Integration API

### Authentication (`/_integration/authn/v1/`)

Exposed by the authentication integration service.

| Method | Path | Description |
|---|---|---|
| `GET` | `/identity` | Returns the current user's username |
| `POST` | `/validate` | Validates a token, returns user, groups and lifetime |
| `POST` | `/login` | Authenticates with username/password, returns JWT |
| `GET` | `/logout` | Clears the authentication cookies |
| `POST` | `/createToken` | Creates a JWT for a specified user |

**Request and response details:**

- **`/identity`** — No request body. Returns `IdentityResponse { user }` with the
  authenticated user's username extracted from the Bearer token or gRPC metadata.
- **`/validate`** — Request body: `ValidateRequest { token }`. Returns
  `ValidateResponse { is_valid, message, details { lifetime, user, groups } }`.
  Served without authentication.
- **`/login`** — Request body: `LoginRequest { credentials { username, password }, options { cookies } }`.
  Returns `LoginResponse { token }` containing the signed JWT. Sets the token as
  an HTTP cookie when `options.cookies` is true.
- **`/logout`** — Request: `LogoutRequest { location }`. Clears the authentication
  cookies and, when `location` is set, returns it as the `Location` header.
- **`/createToken`** — Request body: `CreateTokenRequest { lifetime, user, groups[] }`.
  Returns `CreateTokenResponse { lifetime, user, token, groups[] }`.

Proto: `integrations/authentication/v1/definition/definition.proto`
Implementation: `integrations/authentication/v1/implementation.go`

Key details:
- `Identity` extracts the user from the Bearer token or gRPC metadata
- `Validate` parses the JWT and returns `ValidateResponseDetails` with
  `lifetime`, `user` and `groups`
- `CreateToken` signs a new JWT with the deployment's secret. With the RBAC
  wrapper (`rbac.go`) the caller must be authenticated (not anonymous) and
  allowed `authentication:CreateToken` on the requested user and
  `authentication:CreateTokenGroup` on each requested group, checked with the
  strict evaluator when one is available

### Authorization (`/_integration/authorization/v1/`)

Exposed by the authorization integration service. These are the programmatic
evaluation endpoints used by other services.

| Method | Path | Description |
|---|---|---|
| `POST` | `/evaluate` | Evaluate permission for user + action/resource |
| `POST` | `/evaluate-many` | Batch evaluate multiple action/resource pairs |
| `POST` | `/evaluate-token` | Evaluate permission from a JWT token |
| `POST` | `/evaluate-token-many` | Batch evaluate from a JWT token |
| `POST` | `/refresh` | Re-pull the RBAC state from the pool service |

Proto: `integrations/authorization/v1/definition/definition.proto`, `request.proto`
Implementation: `integrations/authorization/v1/impl.go`

**Request and response details:**

- **`/evaluate`** — Request body: `AuthorizationV1PermissionRequest { user, roles[] (deprecated), action, resource, context }`.
  Returns `AuthorizationV1PermissionResponse { message, effect }`.
- **`/evaluate-many`** — Request body: `AuthorizationV1PermissionManyRequest { user, roles[] (deprecated), items[] }` where
  each item contains `{ action, resource, context }`. Returns
  `AuthorizationV1PermissionManyResponse { message, effect, items[] }` with an
  overall effect and a response per item.
- **`/evaluate-token`** — Request body: `AuthorizationV1PermissionTokenRequest { token, action, resource, context }`.
  Returns `AuthorizationV1PermissionResponse`.
- **`/evaluate-token-many`** — Request body: `AuthorizationV1PermissionTokenManyRequest { token, items[] }`.
  Returns `AuthorizationV1PermissionManyResponse`.

Key details:
- `Evaluate` / `EvaluateMany` accept an explicit `user` field. The `roles` field
  is passed to the evaluator as the request's groups.
- `EvaluateToken` / `EvaluateTokenMany` validate the JWT and evaluate for its
  user and `groups` claim
- All endpoints return an error while the integration is not ready (its RBAC
  cache is older than a minute)
- Setting the `x-arangodb-authorization-refresh: true` request metadata makes
  the integration re-pull the RBAC state before evaluating (read-your-writes)
- Evaluation results are logged at the sidecar authorization layer (`sidecar-authz`):
  - **Deny** — logged at Info level with user, action, resource, and reason
  - **Allow** — logged at Debug level with user, action, resource
- In **central-permissive** mode, the Permissive wrapper logs every decision at
  Info level (method=`Permissive.Evaluate`, "Access Granted" / "Access Denied")
  before overriding denials to allows.

### Mutation Logging and Auditing

Policy, role, user-role-binding and group-role-binding mutations are logged at
Info level (`sidecar-authz` logger) with the acting user and resource name:

- Policy created/updated/deleted
- Role created/updated/deleted
- User role assigned/removed/scope replaced
- Group role assigned/removed/scope replaced

#### Audit Log Format

Each mutation log entry includes:
- **Timestamp** — when the mutation occurred
- **Actor** — the authenticated user who performed the mutation (`user`)
- **Operation** — the log message (e.g. `Policy created`)
- **Resource** — `policy` / `role` name, or `targetUser` / `targetGroup` and `role` for bindings
- **Logger** — `sidecar-authz`

#### Accessing Audit Logs

Audit log entries are emitted to the sidecar container's standard output and can
be accessed via:
- `kubectl logs <pod> -c sidecar` — view live logs from the authorization sidecar
- Standard Kubernetes log aggregation pipelines (e.g., Fluentd, Loki, or
  Elasticsearch) that collect container logs
- Filter for logger `sidecar-authz` at Info level to isolate RBAC mutation events
- In **central-permissive** mode, additional evaluation audit entries are logged
  by the Permissive wrapper (method=`Permissive.Evaluate`) which can be used to
  review permission decisions that were overridden from deny to allow

## CRD Handlers

| CRD | Type files | Handler |
|---|---|---|
| ArangoPermissionPolicy | `pkg/apis/permission/v1alpha1/policy*.go` | `pkg/handlers/permission/policy/` |
| ArangoPermissionRole | `pkg/apis/permission/v1alpha1/role*.go` | `pkg/handlers/permission/role/` |
| ArangoPermissionToken | `pkg/apis/permission/v1alpha1/token*.go` | `pkg/handlers/permission/token/` |
| ArangoPermissionPolicyRoleBinding | `pkg/apis/permission/v1alpha1/policy_role_binding*.go` | `pkg/handlers/permission/policy_role_binding/` |
| ArangoPermissionRoleUserBinding | `pkg/apis/permission/v1alpha1/role_user_binding*.go` | `pkg/handlers/permission/role_user_binding/` |
| ArangoPermissionRoleGroupBinding | `pkg/apis/permission/v1alpha1/role_group_binding*.go` | `pkg/handlers/permission/role_group_binding/` |

Constants and resource names: `pkg/apis/permission/definitions.go`
Type registration: `pkg/apis/permission/v1alpha1/register.go`

## Pool Streaming

The `AuthorizationPoolService` provides server-streaming RPCs for client-side
cache synchronization. They are used by the authorization integration of a Pod,
authenticated with the Pod's token. Each RPC requires the matching action,
evaluated in the configured mode:

| RPC | RBAC Action | Description |
|-----|-------------|-------------|
| `GetPolicy` | `rbac:PoolPolicy` | Initial load of all policies |
| `PoolPolicyChanges` | `rbac:PoolPolicy` | Long-poll for policy changes |
| `GetRole` | `rbac:PoolRole` | Initial load of all roles |
| `PoolRoleChanges` | `rbac:PoolRole` | Long-poll for role changes |
| `GetUserRoleBinding` | `rbac:PoolUserRoleBinding` | Initial load of all user-role bindings |
| `PoolUserRoleBindingChanges` | `rbac:PoolUserRoleBinding` | Long-poll for user-role binding changes |
| `GetGroupRoleBinding` | `rbac:PoolGroupRoleBinding` | Initial load of all group-role bindings |
| `PoolGroupRoleBindingChanges` | `rbac:PoolGroupRoleBinding` | Long-poll for group-role binding changes |

Every ArangoPermissionToken is bound to the `managed:system:rbac-sync` role,
which grants exactly these actions (see
[Predefined Roles](predefined_roles.md#system-roles)).

Key files:
- `pkg/sidecar/services/authorization/definition/pool.proto`
- `pkg/sidecar/services/authorization/impl_client_policy.go`
- `pkg/sidecar/services/authorization/impl_client_role.go`
- `pkg/sidecar/services/authorization/impl_client_user_role_binding.go`
- `pkg/sidecar/services/authorization/impl_client_group_role_binding.go`
- `pkg/sidecar/services/authorization/client/client.go` — streaming client

## Proto Files

| Proto | Package | Service |
|---|---|---|
| `pkg/sidecar/services/authorization/definition/api.proto` | `service` | `AuthorizationAPI` |
| `pkg/sidecar/services/authorization/definition/pool.proto` | `service` | `AuthorizationPoolService` |
| `integrations/authentication/v1/definition/definition.proto` | `authentication` | `AuthenticationV1` |
| `integrations/authorization/v1/definition/definition.proto` | `authorization` | `AuthorizationV1` |
| `integrations/authorization/v1/definition/request.proto` | `authorization` | (messages only) |

## Proto Types

| Proto | Package |
|---|---|
| `pkg/sidecar/services/authorization/types/policy.proto` | `types` |
| `pkg/sidecar/services/authorization/types/role.proto` | `types` |
| `pkg/sidecar/services/authorization/types/user_role_binding.proto` | `types` |
| `pkg/sidecar/services/authorization/types/effect.proto` | `types` |
| `pkg/sidecar/services/authorization/types/context.proto` | `types` |
