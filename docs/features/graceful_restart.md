---
layout: page
title: Graceful Restart
parent: List of all features
nav_order: 36
grand_parent: Resources
---

# Graceful Restart

## Feature Description

When enabled (the default), the operator performs a graceful shutdown of ArangoDB members when they are restarted, using Kubernetes finalizers to let a member leave the cluster cleanly before its pod is deleted (see `pkg/deployment/reconcile/helper_shutdown.go` and `action_kill_member_pod.go`). This is an internal, hidden feature flag (`graceful-shutdown`).

**Why:** Abruptly killing a member pod can leave the cluster waiting on the departed server and slow down rebalancing or synchronization recovery.

**Benefits:**
- Members leave the cluster cleanly on restart, avoiding unnecessary disruption.
- Smoother restarts and upgrades with less recovery work afterward.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.5`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.graceful-shutdown` |
