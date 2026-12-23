---
layout: page
title: Local Volume Replacement Check
parent: List of all features
nav_order: 29
grand_parent: Resources
---

# Local Volume Replacement Check

## Feature Description

When enabled, the operator watches members backed by local storage and, if a member's PersistentVolumeClaim becomes unschedulable (for example because its node is gone), marks the member's volume unschedulable and builds a plan that removes the stale PVC (`RemoveMemberPVC` action) so the member can be re-provisioned on a healthy node. The flag is `--deployment.feature.local-volume-replacement-check` and it is disabled by default.

**Why:** With local (node-bound) storage, losing a node permanently pins the pod to a PVC that can never be scheduled again, leaving the member stuck indefinitely without manual intervention.

**Benefits:**
- Automatically detects and clears unschedulable local volumes so affected members recover on other nodes.
- Reduces manual operator intervention when nodes backing local storage fail or are removed.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.28`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | No |
| Feature flag | `--deployment.feature.local-volume-replacement-check` |
