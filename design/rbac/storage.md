# RBAC Storage

## ArangoDB Collections

All authorization objects are stored in ArangoDB system collections derived
from the `_users` collection properties:

| Collection | Content | Indexes |
|---|---|---|
| `_policies` | Named policies | Unique on `sequence`, TTL on `deleted` |
| `_roles` | Named roles | Unique on `sequence`, TTL on `deleted` |
| `_user_role_bindings` | User-role bindings with scope | Unique on `sequence`, TTL on `deleted` |
| `_group_role_bindings` | Group-role bindings with scope | Unique on `sequence`, TTL on `deleted` |

The TTL index on the `deleted` field provides soft-delete with automatic
cleanup. The TTL duration is configurable via the `--sidecar.auth.deleted-ttl`
flag (default: 30 days / `720h`).

All authorization collections reside in the `_system` database and are managed globally (not per-database). They use a single shard.

## Pooler

Each collection is managed by a `Pooler[T]` instance that:

- Maintains an in-memory map of all documents
- Tracks a monotonic sequence index for change detection
- Provides CRUD operations (`Create`, `Update`, `Delete`, `Item`)
- Supports change polling via `Pool(start)` for streaming updates
- Runs a background goroutine that periodically refreshes from the database

The pooler timeout is 10 seconds by default (`DefaultPoolerTimeout`).

Key file:
- `pkg/sidecar/services/authorization/pool/pool.go`

## Client-Side Sync

The authorization client maintains a streaming connection to the sidecar and
keeps an in-memory cache synchronized:

1. **Initial load** — Calls `GetPolicy()` / `GetRole()` / `GetUserRoleBinding()` /
   `GetGroupRoleBinding()` stream RPCs to fetch all current items.
2. **Continuous polling** — Calls `PoolPolicyChanges()` / `PoolRoleChanges()` /
   `PoolUserRoleBindingChanges()` / `PoolGroupRoleBindingChanges()` with the last
   known index and a 15-second long-poll timeout.
3. **Cache rebuild** — On each update, the `internalCache` is rebuilt with
   parsed policies, roles (role-to-policy mappings), and user and group role bindings.
4. **On-demand refresh** — `Refresh()` (`client/refresh.go`) re-pulls a full
   snapshot of every pool through the `Get*` RPCs. It backs the `refresh`
   endpoints and the `x-arangodb-authorization-refresh` request metadata.

Every pool RPC requires the caller to be allowed the matching `rbac:Pool*`
action (`rbac:PoolPolicy`, `rbac:PoolRole`, `rbac:PoolUserRoleBinding`,
`rbac:PoolGroupRoleBinding`), evaluated in the configured mode. Tokens get these
actions through the `managed:system:rbac-sync` system role (see
[Predefined Roles](predefined_roles.md#system-roles)).

**Sync delay breakdown:**

- Pooler refresh timeout: 10 seconds (default `DefaultPoolerTimeout`). This is how often the sidecar re-reads collections from ArangoDB.
- Client polling interval: 15-second long-poll timeout per `PoolPolicyChanges`/`PoolRoleChanges` call.
- End-to-end propagation: A change written to the database is visible to clients within ~10s (pooler refresh) + network latency. The streaming poll returns immediately when changes are detected, so under normal conditions the delay is dominated by the pooler refresh interval.

The client considers itself unhealthy if policies, roles, user role bindings or
group role bindings haven't been updated within the last minute.

Key files:
- `pkg/sidecar/services/authorization/client/client.go` - Streaming client
- `pkg/sidecar/services/authorization/client/cache.go` - Cache with role/policy maps
- `pkg/sidecar/services/authorization/definition/pool.proto` - Pool service definition

### Failure Behavior

- If the client loses connection to the sidecar, it continues using the **last known cache**. Authorization decisions use stale data until the connection is restored.
- The client health check fails if any pool hasn't been updated within 1 minute, which surfaces in readiness probes. From then on the authorization integration's `Evaluate*` endpoints return an error (see [Architecture](architecture.md#degraded-mode-behavior)).
- Within that minute the system does NOT fall back to deny-all — it uses the last successfully cached policies. This means recently revoked permissions may still be granted until the cache refreshes.
- If the sidecar itself cannot reach ArangoDB, the pooler keeps serving from its in-memory state. New mutations fail but reads continue from cache.

## Role Binding Key Format

User and group role bindings use the key `types.RoleBindingKey(subject, role)`:
`<len(subject)>:<subject>:<role>`. The length prefix makes the key unambiguous
for subjects and roles that contain `:`, so a binding is attributed to the exact
subject. User and group bindings live in separate collections, so a user and a
group with the same name never share a binding.

Keys written in the older `<subject>:<role>` format are converted once in the
background after the binding pools have loaded (`InitService` in `impl.go`,
`types.LegacyRoleBindingKey`).

Key files:
- `pkg/sidecar/services/authorization/types/binding_key.go`
- `pkg/sidecar/services/authorization/impl.go`

## Initializer

The `NewAuthorizer()` function in `pkg/sidecar/services/authorization/impl.go`
creates all four poolers:

```go
policies:          pool.NewPooler[*Policy]("_policies", ...)
roles:             pool.NewPooler[*Role]("_roles", ...)
userRoleBindings:  pool.NewPooler[*UserRoleBinding]("_user_role_bindings", ...)
groupRoleBindings: pool.NewPooler[*UserRoleBinding]("_group_role_bindings", ...)
```

Health checks require all four poolers to be ready. The `Refresh()` method
refreshes all four in sequence.
