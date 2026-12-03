---
layout: page
title: JWT Rotation Support
parent: List of all features
nav_order: 43
grand_parent: Resources
---

# JWT Rotation Support

## Feature Description

Rotates the JWT signing secret used for cluster-internal authentication at runtime, so a new JWT token/secret can be rolled out across the deployment without downtime. The feature is defined as `jwt-rotation` (description "JWT Token rotation in runtime"), is Enterprise-only, hidden, and enabled by default.

**Why:** The shared JWT secret that authenticates servers to one another should be changed periodically (or when compromised), and doing so by restarting members would interrupt the cluster.

**Benefits:**
- Online rotation of the cluster JWT secret with no service interruption.
- Improves security posture and simplifies credential rotation on authenticated Enterprise deployments.

| Property | Value |
|:--- |:--- |
| Operator version | `1.1.0`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.jwt-rotation` |
