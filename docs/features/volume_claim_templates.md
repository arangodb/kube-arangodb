---
layout: page
title: Volume Claim Templates
parent: List of all features
nav_order: 51
grand_parent: Resources
---

# Volume Claim Templates

## Feature Description

Lets you supply a full Kubernetes `PersistentVolumeClaim` template that the operator uses when provisioning storage for ArangoDB members. A template can be set per server group via `spec.<group>.volumeClaimTemplate` and further overridden for an individual member through `ArangoMember` spec overrides, giving precise control over storage class, access modes, capacity, and PVC metadata (labels/annotations).

**Why:** Different members and groups often need different storage characteristics, and the default operator-generated claim is not expressive enough for production storage requirements.

**Benefits:**
- Full control over the PVCs backing each group (storage class, size, access modes, labels/annotations).
- Per-member overrides on top of group-level templates for fine-grained tuning without editing generated resources.

| Property | Value |
|:--- |:--- |
| Operator version | `0.3.11`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | N/A |
