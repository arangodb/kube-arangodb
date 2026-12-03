---
layout: page
title: Rebalancer v2
parent: List of all features
nav_order: 24
grand_parent: Resources
---

# ArangoDB Rebalancer V2 Support

## Feature Description

Uses ArangoDB's built-in cluster rebalancer HTTP API (available from 3.10.0) to compute a shard-movement plan and have the operator enforce it on the cluster, redistributing shards across DB-Servers. It is controlled by `--deployment.feature.rebalancer-v2` and activated per deployment via `spec.rebalancer.enabled: true`; the feature requires ArangoDB `>= 3.10.0`. This is the successor to the operator's original rebalancer and is now the only supported rebalancer path.

**Why:** After scaling, failovers, or uneven shard creation, data and leadership can become unevenly spread across DB-Servers, concentrating load on some nodes; earlier operator-side rebalancing logic has been superseded by the database's own rebalancer.

**Benefits:**
- Evens out shard and leader distribution to balance CPU, memory, and I/O load across DB-Servers.
- Delegates plan computation to the database engine's native, cluster-aware rebalancer rather than duplicating that logic in the operator.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.31`+ |
| ArangoDB version | `>= 3.10.0` |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Alpha |
| Enabled by default | No |
| Feature flag | `--deployment.feature.rebalancer-v2` |

## Overview

ArangoDB as of 3.10.0 provides Cluster Rebalancer functionality via [api](https://docs.arango.ai/arangodb/stable/develop/http-api/cluster/#rebalance).

Operator will use the above functionality to check shard movement plan and enforce it on the Cluster.


## How to use

To enable this feature use `--deployment.feature.rebalancer-v2` arg, which needs be passed to the operator:

```shell
helm upgrade --install kube-arangodb \
https://github.com/arangodb/kube-arangodb/releases/download/$VER/kube-arangodb-$VER.tgz \
  --set "operator.args={--deployment.feature.rebalancer-v2}"
```

To enable Rebalancer in ArangoDeployment:
```yaml
spec:
   rebalancer:
     enabled: true
```