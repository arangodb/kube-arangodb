---
layout: page
title: Operator Single Mode
parent: List of all features
nav_order: 44
grand_parent: Resources
---

# Operator Single Mode

## Feature Description

When `--mode.single` is set, the operator starts each of its controllers (deployment, storage, backup, networking, platform, scheduler) directly via `runWithoutLeaderElection` instead of participating in Kubernetes leader election. This assumes exactly one operator replica is running in the namespace; running more than one with this flag enabled can cause conflicting actions.

**Why:** Leader election adds coordination overhead and API traffic that is unnecessary when only a single operator instance is intended to run.

**Benefits:**
- Skips leader-election machinery for simpler, lower-overhead single-replica deployments.
- Useful for lightweight or development setups where high-availability operator failover is not required.

_Warning: do not run multiple operator replicas with `--mode.single` enabled._

| Property | Value |
|:--- |:--- |
| Operator version | `1.0.4`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | No |
| Feature flag | `--mode.single` |
