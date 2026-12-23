---
layout: page
title: Volume Resizing
parent: List of all features
nav_order: 52
grand_parent: Resources
---

# Volume Resizing

## Feature Description

Performs online expansion of the `PersistentVolumeClaim` backing each ArangoDB member. When the requested storage in the member's volume claim template grows, the operator reconciles a PVC resize action (`actionPVCResize`) that patches the existing PVC's requested capacity, relying on the underlying CSI/storage class `allowVolumeExpansion` support; resizes are run with a bounded concurrency (default `32`) to avoid overwhelming the cluster.

**Why:** Databases outgrow their initially provisioned disks, and recreating members to get larger volumes is disruptive and risks data movement.

**Benefits:**
- Grow member storage in place without deleting/recreating pods or PVCs.
- Concurrency-limited rollout keeps resizes safe on large clusters.

| Property | Value |
|:--- |:--- |
| Operator version | `0.3.11`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | N/A |
