---
layout: page
title: How to collect security events
parent: How to ...
---

# How to collect security events

The operator, the integration sidecar and the gateway can mark the log records which matter for a security audit - who authenticated, what was allowed or denied, what was changed and what failed. Each such record carries a fixed classifier, `arango-security-event-<category>`, so a log pipeline can select the records with a simple filter and route them to an audit store or a SIEM.

Security events are part of the [FIPS 140 mode](../features/fips140.md): they are written while the `fips140` feature is enabled and dropped while it is disabled.

## Enable the security events

The `fips140` feature is enabled by default when the operator runs in the Go FIPS mode (`GODEBUG=fips140=on` or `GODEBUG=fips140=only`). To enable it without the FIPS mode of the runtime, pass the feature flag to the operator, for example with `operator.args` of the chart (see [Additional configuration](additional_configuration.md)):

```yaml
operator:
  args: ["--deployment.feature.fips140=true"]
```

Only the operator needs the setting:

- The integration sidecars follow the operator. They read the setting when they start.
- The gateway receives its access log configuration from the operator.

While the feature is enabled, the records are written whatever `--log.level` is set to, and they are not sampled by `--log.sampling`. A quiet operator (`--log.level=error`) therefore still writes all its security events.

## Where the records are written

All records are written to the standard output of the container which observes the event, next to its regular log lines. Collect the container logs as you do for any other workload.

| Component | Pod | Container | Records |
|:--- |:--- |:--- |:--- |
| Operator | Operator Pod | `operator` | Reconciliation, changes of Kubernetes objects and ArangoDB, secrets, leadership, admission webhooks |
| Integration sidecar | Member and gateway Pods, and other Pods with the injected integration sidecar | `integration` | Authentication, authorization decisions, RBAC changes, gateway logins and sessions, access to the meta, storage, link and events integrations |
| Gateway | Gateway Pods | `server` | One access log line per request |

## Format of the records

The operator and the integration sidecar write the security events with their regular logger, so the records follow `--log.format`. Use the JSON format when the records are parsed:

```yaml
operator:
  args: ["--deployment.feature.fips140=true", "--log.format=json"]
```

A record in the JSON format:

```json
{"level":"warn","security-event":"arango-security-event-violations","user":"alice","roles":["developers"],"action":"db:Drop","resource":"db:database:sales","reason":"Permission denied","time":"2026-12-28T14:40:27Z","message":"Access denied"}
```

The same record in the default `pretty` format:

```
2026-12-28T14:40:27Z WRN Access denied action=db:Drop reason="Permission denied" resource=db:database:sales roles=["developers"] security-event=arango-security-event-violations user=alice
```

| Field | Content |
|:--- |:--- |
| `security-event` | The classifier, `arango-security-event-<category>`. Only security events have this field |
| `level` | `info` for an expected outcome, `warn` for a denied, rejected or failed request, `error` for a failure of the system itself. A few frequent successful events use `debug` |
| `message` | What happened, see [the events](#events) |
| `time` | When the record was written |
| `error` | The error, for failed events |
| other fields | Who and what the event is about, see [the fields](#fields) |

The gateway writes plain access log lines, not JSON. A line starts with the classifier in the same `security-event=<classifier>` form as the `pretty` format, followed by the access log line of the gateway (see [Gateway](../features/gateway.md)):

```
security-event=arango-security-event-api-calls ...
```

The classifier of a gateway line is chosen by the response code: `arango-security-event-authentication` for `401`, `arango-security-event-violations` for `403` and `arango-security-event-api-calls` for all other codes. Each request is logged once. The lines are written also without `spec.gateway.logs.access.enabled`, and always in the default format of the access log, which does not write the query string: `spec.gateway.logs.access.format` does not apply to them.

## Select the records

The literal `arango-security-event-` occurs in every security event of every component and in both formats. A filter on this literal is enough to select all of them, and a filter on the full classifier selects one category.

All security events of the operator:

```bash
kubectl logs --namespace {namespace} deployment/{operator-deployment} --container operator | grep arango-security-event-
```

The denied and rejected requests seen by the integration sidecar of a member:

```bash
kubectl logs --namespace {namespace} {member-pod} --container integration | grep arango-security-event-violations
```

With the JSON format, select by the field and print the parts you need:

```bash
kubectl logs --namespace {namespace} {member-pod} --container integration \
  | jq -c 'select(."security-event" == "arango-security-event-access-control") | {time, message, user, action, resource, reason}'
```

The requests the gateway answered with `401`:

```bash
kubectl logs --namespace {namespace} {gateway-pod} --container server | grep arango-security-event-authentication
```

In a log pipeline, match the literal on the raw line before the line is parsed. Then the same rule covers the JSON records, the `pretty` records and the gateway lines.

## Categories

| Classifier | Records | Written by |
|:--- |:--- |:--- |
| `arango-security-event-authentication` | Logins, token creation and validation, the authentication of gRPC calls and gateway requests | Integration sidecar, operator, gateway |
| `arango-security-event-access-control` | Authorization decisions, changes of the RBAC roles, policies and bindings | Integration sidecar, operator |
| `arango-security-event-account-management` | Changes of users, tokens, certificates, keys and Kubernetes Secrets | Operator, integration sidecar |
| `arango-security-event-system-access` | Start of the operator and its listeners, leadership, new connections to Kubernetes and ArangoDB | Operator, integration sidecar |
| `arango-security-event-configuration-changes` | Changes of the deployment specification, reconciliation actions, changes of Kubernetes objects and Helm releases, requests rejected by the admission webhooks | Operator |
| `arango-security-event-privileged-operations` | Reconciliation actions on members, like rotation, removal, upgrade or maintenance, and Pod deletion | Operator |
| `arango-security-event-data-access` | Access through the meta, storage, link and events integrations, backups, restores and agency changes | Integration sidecar, operator |
| `arango-security-event-violations` | Rejected calls and requests, denied permissions, invalid tokens and certificates, failed TLS handshakes | Integration sidecar, operator, gateway |
| `arango-security-event-api-calls` | gRPC calls, gateway requests, and requests to Kubernetes and ArangoDB which change something or fail | Integration sidecar, operator, gateway |
| `arango-security-event-session-management` | Start, refresh and end of the gateway sessions | Integration sidecar |
| `arango-security-event-system-errors` | Failed actions and reconciliation, failed members, loss of the agency, lost connections and panics | Operator, integration sidecar |

One event can be written under more than one category. A rejected gRPC call, for example, is an `api-calls` record and a `violations` record, and a reconciliation action which rotates the JWT secret is a `privileged-operations` record and an `account-management` record. Such records share their fields, so they can be joined again.

Three categories of the catalog are not written by these components:

- `arango-security-event-audit-log-access`: the access to the audit log is recorded by ArangoDB.
- `arango-security-event-network`: network events which a component observes are recorded as `violations` or `system-errors`.
- `arango-security-event-time-synchronization`: can not be observed from inside a container.

## Events

The tables list the message of each event. Messages are stable enough to read and to search for, but build filters and alerts on the classifier and the fields, not on the message text.

### gRPC calls

Written by the operator and the integration sidecar for each gRPC call they serve, except for the health checks.

| Category | Message | Level |
|:--- |:--- |:--- |
| `authentication` | `Authentication succeeded` | info |
| `authentication` | `Call without credentials` | info |
| `authentication` | `Authentication failed` | warn |
| `authentication` | `Authentication failed, the credentials are not accepted` | warn |
| `api-calls` | `API call succeeded` | info |
| `api-calls` | `API call failed` | warn |
| `violations` | `API call rejected` (the call ended with `Unauthenticated` or `PermissionDenied`) | warn |
| `violations` | `TLS handshake failed` (on the gRPC and the HTTPS listeners) | warn |

Fields: `method`, `peer`, `user`, `superuser`, `code`, `duration`; for a failed TLS handshake `peer` and `reason`. A streaming call is recorded when the stream ends. A client which closes the connection before the handshake, like a TCP probe, is not recorded.

### Tokens and logins

Written by the integration sidecar.

| Category | Message | Level |
|:--- |:--- |:--- |
| `authentication` | `Token validated` | info |
| `authentication` | `Token validation failed` | warn |
| `violations` | `Invalid token` | warn |
| `authentication` | `Token created` | debug |
| `authentication` | `Token creation failed` | error |
| `violations` | `Token creation rejected, the caller is not authenticated` | warn |
| `authentication` | `Login succeeded` | info |
| `authentication` | `Login failed, invalid credentials` | warn |
| `violations` | `Login rejected` | warn |
| `authentication` | `Login failed` | error |
| `session-management` | `Session created` | info |
| `session-management` | `Session ended by the logout` | info |

Fields: `user`, `groups`, `lifetime`, `type`.

### Authorization

Written by the integration sidecar for each decision, and by the service which asks for it.

| Category | Message | Level |
|:--- |:--- |:--- |
| `access-control` | `Access evaluation allowed`, `Permission check allowed` | info |
| `access-control` | `Access evaluation denied`, `Permission check denied` | warn |
| `access-control` | `Access evaluation failed`, `Permission check failed` | error |
| `access-control` | `Permission check denied, no identity` | warn |
| `violations` | `Access denied` | warn |
| `access-control` | `Access denied, allowed by the permissive mode` | warn |
| `access-control` | `Access not decided, allowed by the permissive mode` | warn |
| `access-control` | `Access evaluation failed, allowed by the permissive mode` | error |

Fields: `user`, `superuser`, `roles` (the groups of the caller), `action`, `resource`, `reason`.

The records of the permissive mode show what the enforced mode would deny, see [Enforced RBAC](../features/enforced_rbac.md).

### RBAC management

Written by the integration sidecar which serves the RBAC management API.

| Category | Message | Level |
|:--- |:--- |:--- |
| `access-control` | `Policy created`, `Policy updated`, `Policy deleted` | info |
| `access-control` | `Role created`, `Role updated`, `Role deleted` | info |
| `access-control` | `User role assigned`, `User role removed`, `User role scope replaced` | info |
| `access-control` | `Group role assigned`, `Group role removed`, `Group role scope replaced` | info |

Fields: `policy`, `role`, `targetUser`, `targetGroup` and `user`, the caller who made the change.

### Gateway requests and sessions

Written by the integration sidecar of the gateway Pods, which authenticates the requests of the gateway. The gateway itself adds one access log line per request, see [the format](#format-of-the-records).

| Category | Message | Level |
|:--- |:--- |:--- |
| `authentication` | `Gateway request authenticated` | info |
| `authentication` | `Gateway request without an identity` | info |
| `authentication` | `Gateway request redirected by the login` | info |
| `authentication` | `Gateway authentication failed` | warn |
| `authentication` | `Gateway login succeeded` | info |
| `authentication` | `Gateway login failed` | warn |
| `violations` | `Gateway request denied` | warn |
| `system-errors` | `Gateway request check failed` | error |
| `session-management` | `Session created`, `Session refreshed` | info |
| `session-management` | `Session expired`, `Session not found or ended` | info |
| `session-management` | `Session refresh failed` | warn |
| `account-management` | `User created` | info |
| `account-management` | `User creation failed` | error |

Fields: `method`, `host`, `path` (without the query string), `peer`, `user`, `type`, `expires`, `code`.

A login or a session refresh which fails at the token endpoint of the OpenID provider is recorded with one of the fixed reasons below as its `error`, in the security event and in the standard log. The answer of the provider is not logged, since a provider can repeat the authorization code or the refresh token in it.

| Reason | Meaning |
|:--- |:--- |
| `Token request rejected by the provider: <code>` | The provider answered with one of the error codes of RFC 6749: `invalid_request`, `invalid_client`, `invalid_grant`, `unauthorized_client`, `unsupported_grant_type` or `invalid_scope` |
| `Token request rejected by the provider` | The provider rejected the request without one of these codes |
| `Token request failed at the provider` | The provider answered with a server error (5xx) |
| `Token request timed out`, `Token request cancelled` | The request did not finish |
| `Provider not reachable` | The connection to the provider failed |
| `Invalid token response of the provider` | The provider answered, but not with a token |
| `Session without a refresh token` | The session expired and the provider did not issue a refresh token for it |

The same applies if the configuration of the provider cannot be loaded, for which the request ends with `Gateway request check failed`: the reason is `Provider discovery timed out`, `Provider discovery cancelled`, `Provider not reachable` or `Provider configuration or discovery failed`, and the response of the provider is not logged.

An ID token which cannot be verified is recorded with `ID token expired`, `ID token verification timed out`, `ID token verification cancelled` or `ID token verification failed`. The error of the verification is not logged, since a failed request for the keys of the provider carries the response of the provider.

### Integration data

Written by the integration sidecar for the calls of the meta, storage, link and events integrations.

| Category | Message | Level |
|:--- |:--- |:--- |
| `data-access` | `Data access succeeded` | info |
| `data-access` | `Data access failed` | warn |

Fields: `service`, `operation`, `resource`, `user`, `superuser`, `duration`, `code`.

### Reconciliation

Written by the operator.

| Category | Message | Level |
|:--- |:--- |:--- |
| `configuration-changes` | `Deployment specification changed`, `Deployment specification accepted` | info |
| category of the action | `Operation completed` | info |
| category of the action | `Operation failed`, `Operation aborted` | error |
| `system-errors` | `Action failed`, `Action aborted` | error |
| `system-errors` | `Reconciliation failed`, `Upgrade failed` | error |
| `system-errors` | `Member failed, no plan for its phase`, `Member failed, terminated too often` | error |
| `system-errors` | `Pod failed`, `Pod is gone`, `Pods can not be scheduled` | error |
| `system-errors` | `Agency is not available` | error |
| `system-errors` | `Panic recovered`, `Error during object handling: <error>` | error |

Fields of the actions: `deployment`, `action`, `action-id`, `group`, `member`, `reason`.

The category of an action follows what the action does:

| Category | Actions |
|:--- |:--- |
| `privileged-operations` | Actions on members and the cluster: add, remove, recreate, rotate, upgrade, shut down, hibernate, clean out, resign leadership, maintenance, rebalancing, volume resize and removal |
| `privileged-operations` and `data-access` | Backup restore, compaction |
| `privileged-operations` and `account-management` | Changes of the JWT secrets and the encryption keys |
| `account-management` | Changes of the TLS CA and the TLS certificates, the bootstrap of the user passwords |
| `access-control` | Synchronization of the RBAC permissions |
| `configuration-changes` | Changes of the member Pod specification, the gateway configuration, the license, the topology, the time zone, the TLS SNI, the runtime image, arguments and tolerations |

Actions which only wait or update the status of the deployment are not recorded.

### Secrets, users and backups

Written by the operator.

| Category | Message | Level |
|:--- |:--- |:--- |
| `account-management` | `Secrets changed outside of the operator` | warn |
| `account-management` | `Token generated` | info |
| `account-management` | `User created`, `User removed` | info |
| `account-management` | `User creation failed`, `User removal failed`, `User bootstrap failed` | error |
| `violations` | `Invalid certificate` | warn |
| `data-access` | `Backup operation started`, `Backup operation succeeded` | info |
| `data-access` | `Backup operation failed` | error |
| `configuration-changes` | `Helm operation failed` | error |
| `configuration-changes` | `Change rejected by the admission webhook` | warn |

The names of the Secrets are recorded, never their values.

### Requests to Kubernetes and ArangoDB

Written by the operator and the integration sidecar for the requests they send.

| Category | Message | Level |
|:--- |:--- |:--- |
| `system-access` | `Connection established` | info |
| `api-calls` | `Request succeeded` (a change) | info |
| `api-calls` | `Request failed` | warn |
| `api-calls` | `Requests succeed again` | info |
| category of the change | `Change applied` | info |
| category of the change | `Change failed` | warn |
| `violations` | `Request rejected` (the response code `401` or `403`) | warn |
| `system-errors` | `Connection failed`, `Request failed on the server` | error |

Fields: `target` (`kubernetes` or `arangodb`), `host`, `method`, `duration`, `code`; for Kubernetes `group`, `namespace`, `resource`, `name`, `subresource`; for ArangoDB `path`.

The category of a change to Kubernetes follows the object:

| Category | Change |
|:--- |:--- |
| `account-management` | Secrets |
| `access-control` | Objects of `permission.arangodb.com` and `rbac.authorization.k8s.io` |
| `privileged-operations` | Eviction and deletion of Pods, deletion of PersistentVolumeClaims |
| `system-access` | `exec`, `attach` and `portforward` into a Pod |
| `configuration-changes` | All other objects |

A change to the agency of ArangoDB is recorded as `data-access`.

### Start and leadership

Written by the operator, the listeners also by the integration sidecar.

| Category | Message | Level |
|:--- |:--- |:--- |
| `system-access` | `Operator started` | info |
| `system-access` | `Service listener started` | info |
| `system-access` | `Leadership changed`, `New leader detected` | info |

## Fields

The fields which identify who and what an event is about are named the same in all events:

| Field | Content |
|:--- |:--- |
| `user` | The authenticated user who made the request. Empty for the superuser |
| `superuser` | `true` for a request with the superuser permissions, as sent by the operator and the ArangoDB servers |
| `roles`, `groups` | The groups of the user |
| `peer` | The address of the caller |
| `method` | The gRPC method, or the HTTP method of a request |
| `action`, `resource` | The RBAC action and resource which were evaluated |
| `reason` | Why a request was denied, or why an action runs |
| `code` | The gRPC or HTTP result code |
| `duration` | How long the call took |
| `deployment`, `namespace`, `member`, `group`, `pod` | The object the event is about |

## What is not recorded

To keep the records useful, the constantly repeated traffic of a healthy system is left out:

- the health checks, and the liveness and readiness probes of the operator,
- successful reads from Kubernetes and ArangoDB,
- the updates of Kubernetes leases, events and object status, whether the status is written through the status subresource or with a patch of the object,
- connections to a host which is already connected: `Connection established` is recorded when a host is reached at an address for the first time, and again after the host failed,
- reconciliation actions which only wait or update the status.

A probe or a status update which fails is recorded.

A read from Kubernetes or ArangoDB which fails repeatedly, for example while a member is down, is recorded when it starts to fail, when the failure changes and when it succeeds again (`Requests succeed again`), not with each attempt.

Tokens, passwords, the values of Secrets and the query strings of URLs are never logged.

## Troubleshooting

**No records at all.** Check that the feature is enabled: the operator runs in the Go FIPS mode or has `--deployment.feature.fips140=true` in its arguments. It then writes `Operator started` as a `system-access` record when it starts. If the operator writes records but a sidecar does not, the sidecar was started before the feature was enabled and its Pod has not been updated yet.

**Records of the gateway are missing.** The gateway lines are written by the `server` container of the gateway Pods, not by the operator. The gateway buffers its access log, so a line can appear a few seconds after the request.

**Too many records.** The volume follows the traffic: each gRPC call and each gateway request is recorded. Filter by category at the collector - `api-calls` and `data-access` carry the bulk of a busy system - and keep `violations`, `authentication`, `access-control` and `account-management` for the audit store.
