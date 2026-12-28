---
layout: page
title: FIPS 140 Mode
parent: List of all features
nav_order: 58
grand_parent: Resources
---

# FIPS 140 Mode

## Feature Description

The `fips140` feature (`--deployment.feature.fips140`) is the operator's single switch for FIPS 140 / NIST-compatible behaviour. Its default follows the Go runtime FIPS mode as reported by `crypto/fips140.Enabled()`:

- When the operator binary runs with `GODEBUG=fips140=on` or `GODEBUG=fips140=only`, the feature is **enabled by default**.
- Otherwise it is **disabled by default**.

The default can be forced either way with the feature flag (`--deployment.feature.fips140=true|false`).

Other compliance-sensitive behaviour can base its default on this feature, so enabling FIPS mode aligns the related NIST-compatible behaviour without having to set each flag individually.

**Note on the two Go FIPS modes:** under `fips140=on` the FIPS 140-3 validated crypto module is used but non-approved algorithms (e.g. MD5, SHA-1) still function; under `fips140=only` those non-approved algorithms are refused (they error or panic). `crypto/fips140.Enabled()` — and therefore this feature's default — is true for both.

**Scope:** this gate governs operator *policy* behaviour that keys off FIPS mode. It does not replace the runtime crypto-capability checks in the low-level utilities (resource-name and content checksums, encryption): those select FIPS-approved algorithms based directly on `crypto/fips140.Enabled()` so that they never diverge from what the runtime actually permits.

**Security events:** the operator and the integration sidecar have one logger per security event category. While this feature is enabled, their records are written regardless of `--log.level` and `--log.sampling`, and carry the `arango-security-event-<category>` classifier in the `security-event` field. While it is disabled, the records are dropped. The integration sidecar follows the setting of the operator. See [How to collect security events](../how-to/security_events.md) for the format of the records, the list of the events and their fields, and examples of filters.

| Classifier | Records |
|:--- |:--- |
| `arango-security-event-authentication` | Logins, token creation and validation, the authentication of gRPC calls and gateway requests |
| `arango-security-event-access-control` | Authorization decisions, changes of the RBAC roles, policies and bindings |
| `arango-security-event-account-management` | Changes of users, tokens, certificates, keys and Kubernetes Secrets |
| `arango-security-event-system-access` | Start of the operator and its listeners, leadership, new connections to Kubernetes and ArangoDB |
| `arango-security-event-configuration-changes` | Changes of the deployment specification, reconciliation actions, changes of Kubernetes objects and Helm releases, requests rejected by the admission webhooks |
| `arango-security-event-privileged-operations` | Reconciliation actions on members, like rotation, removal, upgrade or maintenance, and Pod deletion |
| `arango-security-event-data-access` | Access through the meta, storage, link and events integrations, backups, restores and agency changes |
| `arango-security-event-violations` | Rejected calls and requests, denied permissions, invalid tokens and certificates, failed TLS handshakes |
| `arango-security-event-api-calls` | gRPC calls, gateway requests, and requests to Kubernetes and ArangoDB which change something or fail |
| `arango-security-event-session-management` | Start, refresh and end of the gateway sessions |
| `arango-security-event-system-errors` | Failed actions and reconciliation, failed members, loss of the agency, lost connections and panics |

Not recorded are the health checks and probes, repeated connections to a host which is already connected, successful reads from Kubernetes and ArangoDB, and the constantly repeated updates of Kubernetes leases, events and object status. A read from Kubernetes or ArangoDB which fails repeatedly, for example while a member is down, is recorded when it starts to fail, when the failure changes and when it succeeds again. The access to the audit log is recorded by ArangoDB. Tokens, passwords and the query strings of URLs are never logged.

**Benefits:**
- One switch to align the operator's compliance-sensitive behaviour with the runtime FIPS mode.
- Sensible default: no extra flags needed when the binary is already built/run for FIPS.
- A single feature other NIST/FIPS-oriented features can depend on.

| Property | Value |
|:--- |:--- |
| Operator version | `1.5.0`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Alpha |
| Enabled by default | Only in FIPS mode (`GODEBUG=fips140=on`/`only`) |
| Feature flag | `--deployment.feature.fips140` |
