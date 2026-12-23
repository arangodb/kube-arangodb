---
layout: page
title: ArangoPlatform OpenID SSO Refresh
parent: List of all features
nav_order: 16
grand_parent: Resources
---

# ArangoPlatform OpenID SSO Refresh

## Feature Description

Extends ArangoPlatform OpenID SSO with OIDC refresh-token handling, controlled per deployment by `spec.gateway.authentication` OpenID `features.refreshEnabled` (default `false`). When enabled, the gateway uses the provider's refresh tokens to renew a user's session rather than forcing a fresh interactive login, and related OpenID `features` such as `stateMaxAge` tune the session/CSRF state behavior. It is marked Alpha / experimental in the code.

**Why:** Without refresh support, SSO sessions expire with the initial token's lifetime, forcing users to re-authenticate against the identity provider more often.

**Benefits:** Longer-lived, seamlessly renewed SSO sessions that improve the user experience while still honoring the identity provider's token lifecycle. Still experimental and off by default.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.49`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Alpha |
| Enabled by default | Yes |
| Feature flag | N/A |
