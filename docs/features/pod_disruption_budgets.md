---
layout: page
title: Pod Disruption Budgets
parent: List of all features
nav_order: 48
grand_parent: Resources
---

# Pod Disruption Budgets

## Feature Description

The operator creates and maintains Kubernetes PodDisruptionBudgets for the ArangoDB server groups so that voluntary disruptions (such as node drains) cannot evict too many members at once. In cluster mode running in production, `EnsurePDBs` sets the minimum available to `count - 1` for Agents and DBServers (keeping quorum), caps Coordinators so at least the group minus one but no fewer than two stay available, and also covers SyncMasters/SyncWorkers and Gateways when those are enabled.

**Why:** Node maintenance and other voluntary evictions could otherwise remove enough members to break agency quorum or data availability.

**Benefits:**
- Protects cluster quorum and shard availability during node drains and rolling maintenance.
- Automatically keeps the disruption budgets in sync with the desired group sizes.

| Property | Value |
|:--- |:--- |
| Operator version | `0.3.11`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | N/A |
