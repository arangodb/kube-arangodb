---
layout: page
title: Operator Maintenance Management Support
parent: List of all features
nav_order: 40
grand_parent: Resources
---

# Operator Maintenance Management Support

## Feature Description

When enabled (the default), the operator manages the ArangoDB cluster supervision maintenance mode during reconciliation: it enables maintenance before disruptive plan actions and disables it afterwards, and it reconciles the agency maintenance state against `spec.database.maintenance` (see `withMaintenance`/`withMaintenanceStart` in `pkg/deployment/reconcile/helper_wrap.go` and `createMaintenanceManagementPlan` in `plan_builder_maintenance.go`). It applies to cluster mode (not single) and is a hidden flag.

**Why:** During operator-driven changes such as rotations and upgrades, ArangoDB's internal supervision would otherwise try to rebalance/heal shards concurrently, interfering with the operator's actions.

**Benefits:**
- Suspends agency supervision around disruptive operations to avoid conflicting automatic shard moves.
- Keeps the cluster's maintenance state in sync with the deployment spec (while respecting in-progress HotBackups).
- Controlled via `--deployment.feature.maintenance`.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.0`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.maintenance` |
