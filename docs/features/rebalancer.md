---
layout: page
title: Rebalancer
parent: List of all features
nav_order: 55
grand_parent: Resources
---

# ArangoDB Rebalancer Support

## Feature Description

Enables the operator's shard rebalancer for an ArangoDeployment (`spec.rebalancer.enabled: true`). The operator computes shard move jobs to even out shard/leader distribution across DB servers, submits them to the Agency, and tracks each job's phase through the agency cache until completion.

**Why:** Over time, scaling, failures, and uneven initial placement leave shards and leaders unevenly distributed across DB servers, hurting load balance.

**Benefits:**
- Automatically redistributes shards for more even load across DB servers.
- Move jobs are tracked to completion through the agency cache, so rebalancing is managed rather than fire-and-forget.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.15`+ |
| ArangoDB version | `>= 3.8.0` |
| Kubernetes | Any |
| Edition | Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | N/A (enabled via `spec.rebalancer.enabled`) |

## How to use

To enable Rebalancer in ArangoDeployment:
```yaml
spec:
   rebalancer:
     enabled: true
```