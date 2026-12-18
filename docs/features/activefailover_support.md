---
layout: page
title: ActiveFailover Support
parent: List of all features
nav_order: 46
grand_parent: Resources
---

# ActiveFailover Support

## Feature Description

Enables the operator to deploy and manage ArangoDB in Active-Failover mode, where a single leader serves requests and one or more followers stand by to take over on failure. The feature is defined as `active-failover` ("Support for ActiveFailover mode") and is enabled by default; a companion `failover-leadership` feature covers leadership handling in fail-over mode. Both are constrained to ArangoDB versions `< 3.12`, as Active-Failover is being retired in newer releases.

**Why:** Some workloads need a highly available single-writer topology with automatic failover rather than a full sharded cluster.

**Benefits:**
- Managed single-leader deployments with automatic promotion of a standby on leader failure.
- Simpler HA option than a full cluster for compatible (pre-3.12) ArangoDB versions.

| Property | Value |
|:--- |:--- |
| Operator version | `1.0.0`+ |
| ArangoDB version | < 3.12.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.active-failover` |
