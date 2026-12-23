---
layout: page
title: TLS Runtime Rotation Support
parent: List of all features
nav_order: 42
grand_parent: Resources
---

# TLS Runtime Rotation Support

## Feature Description

Rotates the TLS keyfiles used by ArangoDB servers at runtime so renewed or replaced certificates are picked up without recreating pods or interrupting client connections. The feature is defined as `tls-rotation` (description "TLS Keyfile rotation in runtime"), is Enterprise-only, and is enabled by default.

**Why:** TLS certificates expire and must be renewed; rotating them by restarting every member would otherwise mean repeated, coordinated downtime.

**Benefits:**
- Zero-downtime renewal of server TLS certificates.
- Keeps deployments continuously secured and reduces the operational cost of certificate lifecycle management.

| Property | Value |
|:--- |:--- |
| Operator version | `1.1.0`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.tls-rotation` |
