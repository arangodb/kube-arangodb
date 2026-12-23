---
layout: page
title: AgencyCache
parent: List of all features
nav_order: 53
grand_parent: Resources
---

# AgencyCache

## Feature Description

Maintains an in-memory, operator-side cache of the ArangoDB Agency state that is periodically reloaded from the Agency leader, so the operator reads cluster plan/current/health information from this cache instead of querying the Agency on every reconcile. The cache tracks shard sync state, agency health, and leadership, and exposes it to reconciliation logic (plan building, rebalancing, maintenance, leadership checks).

**Why:** Repeatedly polling the Agency directly for every member and every reconcile loop scales poorly and becomes the bottleneck on large deployments.

**Benefits:**
- Raises the node/member count the operator can manage by cutting direct Agency queries.
- Provides a consistent, reusable snapshot of cluster state across reconcile actions, with health/serving metrics for observability.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.30`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | N/A |
