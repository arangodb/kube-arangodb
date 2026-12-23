---
layout: page
title: Failover Leader service
parent: List of all features
nav_order: 35
grand_parent: Resources
---

# Failover Leader service

## Feature Description

This feature targets Active Failover mode (ArangoDB `< 3.12`). The operator attaches the `deployment.arangodb.com/leader=true` label to the current Leader member and removes it from Followers, so the Kubernetes Services that select on that label route client traffic to the Leader (see `pkg/deployment/resources/services.go` and the pod inspector/probe handling).

**Why:** In Active Failover deployments only the Leader accepts writes, so Services need a reliable way to always point at whichever member currently holds leadership.

**Benefits:**
- Automatically steers Service traffic to the active Leader as leadership changes.
- Keeps client endpoints stable across failovers.
- Disabled by default; enable with `--deployment.feature.failover-leadership`. Note: during a transient double-leader situation the operator removes the label from all members, which can briefly interrupt routing.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.13`+ |
| ArangoDB version | `< 3.12.0` |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | No |
| Feature flag | `--deployment.feature.failover-leadership` |

## Overview

This feature is designed to solve the problem with the Leader service in Active Failover mode.
It attaches the `deployment.arangodb.com/leader=true` label to the Leader member of the cluster.
If a member is a Follower, then this label is removed.
Above labels are used by the cluster Services to route the traffic to the Leader member.

In case of double Leader situation (which will be fixed in future versions of ArangoDB), 
the operator will remove the `deployment.arangodb.com/leader=true` label from all members, 
which will cause the cluster outage.

## How to use

This feature is disabled by default.
To enable it use `--deployment.feature.failover-leadership ` arg, which needs be passed to the operator:

```shell
helm upgrade --install kube-arangodb \
https://github.com/arangodb/kube-arangodb/releases/download/$VER/kube-arangodb-$VER.tgz \
  --set "operator.args={--deployment.feature.failover-leadership}"
```
