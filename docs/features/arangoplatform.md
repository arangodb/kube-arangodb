---
layout: page
title: ArangoPlatform
parent: List of all features
nav_order: 17
grand_parent: Resources
---

# ArangoPlatform

## Feature Description

Enables the ArangoPlatform solution on top of an ArangoDeployment, centered on an operator-managed gateway group (`spec.gateway.enabled`) that fronts the deployment, together with the supporting Platform custom resources (charts, storage, services) and webhooks. With the platform enabled the gateway exposes and routes platform services and authentication (e.g. OpenID SSO) for the deployment.

**Why:** Running ArangoDB as a platform (with managed services, storage, and a unified authenticated entrypoint) requires coordinated gateway and resource management that a plain ArangoDeployment does not provide.

**Benefits:** A single operator-managed gateway entrypoint with integrated services, storage, and SSO on top of an existing ArangoDeployment, enabling the broader ArangoPlatform feature set.

| Property | Value |
|:--- |:--- |
| Operator version | `1.5.0`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | N/A |
