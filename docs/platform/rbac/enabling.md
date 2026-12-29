---
layout: page
title: Enabling RBAC
parent: RBAC
grand_parent: ArangoDBPlatform
nav_order: 1
---

# Enabling RBAC

ArangoPlatform RBAC lets you control **who** (users and groups) can perform **which actions**
(defined by roles and policies) against a deployment. This page shows how to turn it on, roll it out
safely, and authenticate to the RBAC API.

> **Alpha feature.** RBAC is currently `v1alpha1`. APIs, CRD schemas, and behavior may change in future
> releases without notice.

## How it works at a glance

RBAC is evaluated by the **authorization integration sidecar** that runs next to each deployment. It can
enforce permissions at two levels:

1. **Platform & management layer** (always, once RBAC is on) — requests to the platform services and to
   the RBAC management API (`/_management/permissions/*`) are authorized by the sidecar.
2. **Database core** (optional, via [core-rbac](#core-database-enforcement-core-rbac)) — `arangod` itself
   delegates authorization of normal database operations to the same sidecar.

## Before you start

RBAC requires all of the following on the `ArangoDeployment`:

- **Gateway integration enabled** — the sidecar is injected and the `/_management` route is published.
- **Authentication enabled** — RBAC needs a JWT secret. If `spec.authentication.jwtSecretName` is
  `"None"`, authorization is skipped entirely (see [Authentication & JWT](#authentication--jwt)).
- **ArangoDB 3.12 or newer** — the authorization sidecar is not available on 3.11.x.

## Step 1 — Turn on the feature flags

RBAC is controlled by operator feature flags (all depend on gateway integration). Since 1.5.0 `central-services` and `rbac-enforced` are enabled by default, so RBAC is **enforced** out of the box:

| Flag | Default | What it does |
|---|---|---|
| [`--deployment.feature.central-services`](../../features/central_services.md) | on | Starts the central authorization service in the sidecar (RBAC in *permissive* mode). |
| [`--deployment.feature.rbac-enforced`](../../features/enforced_rbac.md) | on | Switches from *permissive* to *enforced* — denied requests are blocked. Set it to `false` to run in *permissive* mode. |
| [`--deployment.feature.rbac-coredb`](../../features/rbac_coredb.md) | off | Extends enforcement to the **database core** (see [below](#core-database-enforcement-core-rbac)). Requires the two flags above. |

Set them on the **operator** (not the deployment). For example, to start in *permissive* mode, via Helm values:

```yaml
operator:
  args:
    - "--deployment.feature.rbac-enforced=false"
```

or with `--set`:

```bash
helm upgrade --install kube-arangodb arangodb/kube-arangodb \
  --set "operator.args={--deployment.feature.rbac-enforced=false}"
```

## Step 2 — Roll out safely (permissive → enforced)

The mode is chosen automatically from the flags you enabled:

| `central-services` | `rbac-enforced` | Mode | Behavior |
|---|---|---|---|
| off | – | `always` | No authorization — every request is allowed (`--deployment.feature.central-services=false`). |
| on | off | `central-permissive` | Policies are **evaluated and denials logged**, but nothing is blocked - except minting tokens, managing RBAC and Meta calls that carry a secret, see the note below. |
| on | on | `central` | **Enforced** — denied requests are rejected. |

Recommended rollout:

1. **Start permissive.** Set `rbac-enforced=false` (see above). Exercise your workloads and watch the logs for
   denials (see [Verify](#verify-its-working)). Fix your [roles and policies](policies.md) and
   [bindings](user_bindings.md) until the denials stop.
2. **Enforce.** Remove the `rbac-enforced=false` override (enforced is the default). Denied requests are now blocked.
3. **(Optional) Enforce in the core.** Add `rbac-coredb` once you are confident.

> **Heads-up:** `central-permissive` mode relaxes authorization for ordinary requests only. Two things
> stay enforced in every mode, because being allowed them would let a caller become any user or rewrite
> the rules before they are enforced: **minting tokens** (`authentication:CreateToken`) and the **RBAC
> management API** (`rbac:*`) always require a valid token and the matching permission. **Meta calls that
> carry a secret** (`meta:GetKey`, `meta:UpdateKey`, `meta:DeleteKey`) require both in permissive mode too.
> A server token and the built-in `root` binding have both; anyone else needs a grant. The services of the
> ArangoDB Platform come with theirs since release 4.3.0. Other requests to the central services are still
> accepted **without** a token in permissive mode (they are evaluated as `system:anonymous` and allowed),
> so don't treat permissive mode as secure.

## Core database enforcement (core-rbac)

By default, RBAC guards the platform and management layer, but the ArangoDB **core** (normal database
reads/writes) is not gated by platform RBAC. Enabling **core-rbac** (`--deployment.feature.rbac-coredb`)
points the serving member's `arangod` at the local sidecar with
`--server.external-rbac-service=http://127.0.0.1:<port>`, so the database core authorizes every
operation through the same policies.

- It is **off by default** and only takes effect when both `central-services` and `rbac-enforced` are
  enabled.
- Turn it on only after enforced mode is working, so a misconfigured policy can't lock you out of the
  database itself.

## Authentication & JWT

RBAC always runs on top of ArangoDB authentication, so **every authorized request carries a JWT** signed
with the deployment's JWT secret (`spec.authentication.jwtSecretName`). The sidecar reads these claims:

| Claim | Use |
|---|---|
| `preferred_username` | The user whose [role bindings](user_bindings.md) are evaluated. |
| `groups` | Group names used for [group role bindings](group_bindings.md). |
| `exp` | Token expiry. |

Roles are **not** read from the token — they are resolved from the user's and groups' bindings at
evaluation time. A request is allowed when:

- it is a **superuser token** (no `preferred_username` and no `groups` — this is what the operator uses
  internally), **or**
- the user is `root` (bound to the reserved `managed:predefined:super-admin` role), **or**
- the user's bindings grant the required `rbac:*` action (e.g. `rbac:ListRole`, `rbac:AssignUserRole`).

### Creating a token

By default the JWT secret is symmetric (HS256), so you can mint a superuser token from it:

```bash
SECRET=$(kubectl get secret <jwtSecretName> -o jsonpath='{.data.token}' | base64 -d)
TOKEN=$(python3 -c 'import jwt,sys,time; n=int(time.time()); print(jwt.encode({"iss":"arangodb","server_id":"admin","iat":n,"exp":n+3600}, sys.argv[1], algorithm="HS256"))' "$SECRET")

curl -H "Authorization: Bearer $TOKEN" https://<gateway>/_management/permissions/role
```

> **Asymmetric keys:** if the [JWT Asymmetric Key](../../features/jwt_asymmetric_key.html) feature
> (`--deployment.feature.jwt-asymmetric-key`, enabled by default since 1.5.0) is active - ArangoDB ≥ 3.12.8 - tokens are signed with an
> asymmetric key instead of HS256 — mint them with the deployment's signing key and the matching
> algorithm. For day-to-day access, prefer issuing scoped user tokens over the superuser token.

## Verify it's working

Check that the sidecar is active:

```bash
kubectl get arangodeployment <name> -o jsonpath='{.status.conditions}' \
  | jq '.[] | select(.type == "GatewaySidecarEnabled")'
```

Confirm the mode from the inventory (`security.authorization` is `AuthorizationRBAC` when RBAC is on):

```bash
curl -H "Authorization: Bearer $TOKEN" https://<gateway>/_inventory
```

Watch for denials in the logs (in permissive mode each denial is logged at Info with the user, action,
resource, and reason):

```bash
# operator
kubectl logs -n <namespace> deployment/arango-operator-operator -c operator | grep -iE "authz|permission|rbac"
# sidecar (from an ArangoDB pod)
kubectl logs -n <namespace> <pod-name> -c sidecar | grep -iE "authz|permission"
```

## Next steps

- Define [Policies and Roles](policies.md) and use the [Predefined Roles](predefined_roles.md).
- Grant access with [User](user_bindings.md) and [Group](group_bindings.md) role bindings.
- Issue scoped [Permission Tokens](tokens.md).
- Understand propagation and edge cases in [RBAC Runtime Behavior](behavior.md).
