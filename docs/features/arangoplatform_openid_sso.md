---
layout: page
title: ArangoPlatform OpenID SSO
parent: List of all features
nav_order: 15
grand_parent: Resources
---

# ArangoPlatform OpenID SSO

## Feature Description

Adds OpenID Connect single sign-on support to the ArangoPlatform gateway: an ArangoDeployment's `spec.gateway.authentication` of type `OpenID` references a Secret holding OIDC `client` (id/secret), `provider` (issuer), and callback `endpoint` configuration, and the gateway performs the OAuth2/OIDC authorization-code flow (issuer discovery, ID-token verification, configurable scopes and username claim) with `spec.gateway.createUsers` optionally provisioning users from SSO logins.

**Why:** Platform deployments need to delegate user authentication to an external identity provider (e.g. AWS Cognito, Keycloak) instead of managing credentials directly in ArangoDB.

**Benefits:** Centralized, standards-based login via any OpenID Connect provider, with automatic user creation and configurable claim/scope mapping, so access can be managed through the organization's IdP.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.49`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Beta |
| Enabled by default | Yes |
| Feature flag | N/A |
