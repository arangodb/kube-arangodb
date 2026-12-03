---
layout: page
title: Encryption Key Rotation Support
parent: List of all features
nav_order: 41
grand_parent: Resources
---

# Encryption Key Rotation Support

## Feature Description

Lets the operator rotate the data-at-rest encryption keys of an Enterprise deployment while the cluster keeps running, so new keys can be added and old ones retired without restarting the ArangoDB servers. The feature is defined as `encryption-rotation` (description "Encryption Key rotation in runtime") and is Enterprise-only, hidden, and disabled by default.

**Why:** Encryption keys should be changed periodically for security and compliance, but doing so by recreating pods causes downtime and operational risk.

**Benefits:**
- Rotate encryption-at-rest keys online, without a full deployment restart.
- Supports key-management hygiene (regular rotation, retiring compromised keys) on encrypted Enterprise deployments.

_Note: this feature is currently in a Not Supported state and gated behind `--deployment.feature.encryption-rotation`._

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.0`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Enterprise |
| State | Not Supported |
| Enabled by default | No |
| Feature flag | `--deployment.feature.encryption-rotation` |
