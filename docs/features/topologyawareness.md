---
layout: page
title: TopologyAwareness
parent: List of all features
nav_order: 56
grand_parent: Resources
---

# TopologyAwareness

## Feature Description

Distributes a cluster's members (agents, coordinators, DB servers) evenly across Kubernetes topology zones, using a configurable node label (default `topology.kubernetes.io/zone`) and a declared zone count (`spec.topology`). The operator assigns each new member to the zone holding the fewest members of its group, and never co-locates two members of the same group in one zone until every zone already has one; members report a `TopologyAware` condition in status.

**Why:** If many members of the same group land in a single zone, losing that zone can take down a quorum or a disproportionate share of the cluster.

**Benefits:**
- Zone-level fault tolerance: a single zone failure leaves working members of each group in other zones.
- Automatic, balanced placement (not available in `Single` mode) with per-member visibility via the `TopologyAware` condition.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.4`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | N/A |
