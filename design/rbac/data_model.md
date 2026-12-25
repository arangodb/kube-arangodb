# RBAC Data Model

## Policy

A Policy contains a list of statements. Each statement has an effect
(Allow/Deny), a list of actions, and a list of resources.

```protobuf
message Policy {
  repeated PolicyStatement statements = 1;
  string description = 2;
}

message PolicyStatement {
  Effect effect = 1;
  repeated string resources = 2;
  repeated string actions = 3;
  string description = 4;
}

enum Effect {
  Deny = 0;
  Allow = 1;
}
```

### Action Format

Actions use the format `<namespace>:<name>` (e.g. `rbac:ListRole`,
`database:write`). Patterns are split on `:` and matched segment by segment.
Each segment is exact, a prefix (`List*`), a suffix (`*Role`) or `*`:

| Pattern | Example | Matches |
|---|---|---|
| Exact | `rbac:ListRole` | Only `rbac:ListRole` |
| Wildcard all | `*` | Everything |
| Prefix | `rbac:*` | `rbac:ListRole`, `rbac:CreatePolicy`, etc. |
| Segment prefix | `*:List*` | `rbac:ListRole`, `rbac:ListPolicy`, etc. |

Resources use the same matching. A resource may have any number of segments;
when the last pattern segment is `*` it also matches all remaining segments
(`db:*` matches `db:a` and `db:a:b`). A segment cannot start and end with `*`.
An empty action never matches. The request `context` is not used in matching.

### Validation

- Actions must be `*` or `<namespace>:<name>` format with a non-empty namespace and name
- Resources must be non-empty strings
- Effect must be `Allow` or `Deny`

Key files:
- `pkg/sidecar/services/authorization/types/policy.proto`
- `pkg/sidecar/services/authorization/types/policy.go`
- `pkg/sidecar/services/authorization/client/policy.go`

## Role

A Role is a named collection of policy references. Roles do not carry scope:
the scope is applied when a role is bound to a user or a group.

```protobuf
message Role {
  repeated string policies = 1;
  Policy scope = 3 [deprecated = true];
  string description = 4;
}
```

- `policies` - List of named policy references (resolved from the `_policies` collection)
- `scope` - **Deprecated** and ignored during evaluation. It is validated only
  when present, for backward compatibility with roles that still carry it.

Key files:
- `pkg/sidecar/services/authorization/types/role.proto`
- `pkg/sidecar/services/authorization/types/role.go`
- `pkg/apis/permission/v1alpha1/role_spec.go`

## Role Bindings (user and group)

A binding assigns a role to a subject with an inline scope policy. This allows
the same role to be scoped differently per subject. User and group bindings
share the same proto type:

```protobuf
message UserRoleBinding {
  string role = 1;
  Policy scope = 2;
}
```

Both `role` and `scope` are required fields.

| Binding | Subject | Collection |
|---|---|---|
| User role binding | ArangoDB user name | `_user_role_bindings` |
| Group role binding | Group name from the JWT `groups` claim | `_group_role_bindings` |

Bindings are keyed by `types.RoleBindingKey(subject, role)`, which is
`<len(subject)>:<subject>:<role>` (e.g. `5:alice:managed:predefined:coredb-reader`).
The length prefix makes the key unambiguous for subjects that contain `:`.
Keys in the older `<subject>:<role>` format are migrated once in the background
when the sidecar starts (`LegacyRoleBindingKey`).

Key files:
- `pkg/sidecar/services/authorization/types/user_role_binding.proto` - Proto definition
- `pkg/sidecar/services/authorization/types/user_role_binding.go` - Hash, Clean, Validate
- `pkg/sidecar/services/authorization/types/binding_key.go` - `RoleBindingKey()`, `LegacyRoleBindingKey()`

## Scoped Policy

Evaluation works on one `ScopedPolicy` per binding: the policies of the bound
role and the scope of the binding. A permission is granted through a binding
only when **both** the scope **and** the role's policies allow it. Bindings
without a scope do not contribute. See [Evaluation](evaluation.md).

## Sidecar Resource Naming Convention

When CRDs are reconciled into the sidecar, resources get these names:

| Source | Sidecar Name Pattern |
|---|---|
| ArangoPermissionPolicy | `managed:operator:<crd-name>` |
| ArangoPermissionRole | `<crd-name>` |
| ArangoPermissionToken (managed role) | `managed:operator:<crd-uid>` |
| ArangoPermissionToken (managed policy) | `managed:operator:<crd-uid>:policy` |
| Predefined roles and their policies | `managed:predefined:<role>` |
| System roles and their policies | `managed:system:<role>` |

Bindings refer to a role either by CRD `name` or by the exact sidecar name in
`direct` (`ArangoPermissionBindingRef`), the latter is how predefined roles are
referenced.

Bindings may not reference reserved roles: `managed:predefined:super-admin` and
every `managed:system:` role (`permission.IsReservedRoleName`). Such a
PolicyRoleBinding, RoleUserBinding or RoleGroupBinding is rejected by spec
validation.

### Role Policies List Assembly

The Role handler builds the sidecar role's `policies` list entirely from
`ArangoPermissionPolicyRoleBinding` CRDs. It lists the bindings labeled with
the role name, resolves each bound policy to its sidecar name
(`managed:operator:<policy-crd-name>`) and records them in `status.policies`.

This means modifying bindings (create/delete) causes the Role handler to
re-render the sidecar role with the updated policies list on next reconcile.

## CRD to Proto Mapping

The following Kubernetes CRDs map to the internal proto types:

| CRD | Proto Type | Description |
|---|---|---|
| ArangoPermissionPolicy | Policy | Defines a named policy with statements |
| ArangoPermissionRole | Role | Defines a role (policy container); policies attached via PolicyRoleBinding |
| ArangoPermissionPolicyRoleBinding | _(operational)_ | Binds a Policy to a Role; adds the policy name to the Role's `policies` list |
| ArangoPermissionRoleUserBinding | UserRoleBinding | Binds a Role to a user with an inline scope |
| ArangoPermissionRoleGroupBinding | UserRoleBinding (group pool) | Binds a Role to a group with an inline scope |
| ArangoPermissionToken | Policy, Role, UserRoleBinding | Creates a user, an optional managed policy/role, and binds the token's roles to the user |

### ArangoPermissionPolicyRoleBinding

This CRD does not map directly to a single proto type. Instead, the Role
handler reads all bindings targeting a role and assembles the full
`policies` list on the sidecar role document. The CRD spec contains:

- `deployment` (required) - Reference to the ArangoDB deployment
- `policy` (required) - Reference to the ArangoPermissionPolicy
- `role` (required) - Reference to the role (`name` of an ArangoPermissionRole, or `direct` sidecar name)

The binding handler validates that both the referenced Policy and Role exist
and are ready. On deletion, the finalizer ensures the binding is cleanly
removed, triggering the Role handler to rebuild its policies list without
the removed binding.

Key files:
- `pkg/apis/permission/v1alpha1/policy_role_binding.go` - CRD type definition
- `pkg/apis/permission/v1alpha1/policy_role_binding_spec.go` - Spec with validation
- `pkg/apis/permission/v1alpha1/policy_role_binding_status.go` - Status
- `pkg/handlers/permission/policy_role_binding/handler.go` - Reconciliation handler
- `pkg/handlers/permission/policy_role_binding/handler_references.go` - Policy/Role resolution

### ArangoPermissionRoleUserBinding

This CRD maps to a user role binding in the sidecar's `_user_role_bindings`
collection (created with `APIAssignUserRole`, updated with
`APIReplaceUserRoleScope`, removed with `APIRemoveUserRole`). The CRD spec contains:

- `deployment` (required) - Reference to the ArangoDB deployment
- `role` (required) - Role reference (`name` for CRD name, or `direct` sidecar name)
- `userName` (required) - Username to assign the role to
- `scope` (required) - Inline policy (statements with effect/actions/resources)

Key files:
- `pkg/apis/permission/v1alpha1/role_user_binding.go` - CRD type definition
- `pkg/apis/permission/v1alpha1/role_user_binding_spec.go` - Spec with validation
- `pkg/apis/permission/v1alpha1/role_user_binding_status.go` - Status
- `pkg/handlers/permission/role_user_binding/` - Reconciliation handler

### ArangoPermissionRoleGroupBinding

This CRD maps to a group role binding in the sidecar's `_group_role_bindings`
collection (`APIAssignGroupRole`, `APIReplaceGroupRoleScope`,
`APIRemoveGroupRole`). It applies to every request whose JWT `groups` claim
contains the group. The CRD spec contains:

- `deployment` (required) - Reference to the ArangoDB deployment
- `role` (required) - Role reference (`name` for CRD name, or `direct` sidecar name)
- `groupName` (required) - Group to assign the role to
- `scope` (required) - Inline policy (statements with effect/actions/resources)

Key files:
- `pkg/apis/permission/v1alpha1/role_group_binding.go` - CRD type definition
- `pkg/apis/permission/v1alpha1/role_group_binding_spec.go` - Spec with validation
- `pkg/apis/permission/v1alpha1/role_group_binding_status.go` - Status
- `pkg/handlers/permission/role_group_binding/` - Reconciliation handler

## Relationships

```
ArangoPermissionPolicy
       ^
       | (policy)
ArangoPermissionPolicyRoleBinding
       | (role)
       v
ArangoPermissionRole  (or a predefined role via `direct`)
       ^                                   ^
       | (role)                            | (role)
ArangoPermissionRoleUserBinding     ArangoPermissionRoleGroupBinding
       | (userName, scope)                 | (groupName, scope)
       v                                   v
     User                         Group (JWT `groups` claim)
```

When evaluating permissions for a request, the system builds a `ScopedPolicy`
per binding:
1. All user role bindings of the request's user
2. All group role bindings of the groups in the request's JWT
3. For each binding: the policies of the bound role, bounded by the binding's scope
4. A permission is granted when, for at least one binding, the scope allows it
   and the role's policies allow it
