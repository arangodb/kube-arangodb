---
layout: page
title: ArangoDB 3.10 Support
parent: List of all features
nav_order: 69
grand_parent: Resources
---

# ArangoDB 3.10 Support

## Feature Description

Enables the operator behavior that relies on capabilities added in ArangoDB 3.10, for members running an ArangoDB 3.10 or later image:

- A DBServer is put into member maintenance mode while it is restarted or rotated, and taken out of it afterwards. Member maintenance left enabled without a matching plan is disabled again, and it is disabled early when a member that is no longer ready still leads shards that can fail over to another replica.
- The DBServers report their startup progress, so their startup and liveness probes run through the operator probe command, which follows that progress, without a fixed failure threshold. A DBServer that is still recovering is not restarted for taking long.

**Why:** Restarting a DBServer without member maintenance makes the cluster react to a member it is about to get back, and a fixed startup probe can kill a DBServer during a long recovery.

**Benefits:** Smoother DBServer restarts and rotations, and probes that follow the real startup progress. Keep it enabled; disabling it falls back to the pre-3.10 behavior.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.16`+ |
| ArangoDB version | >= 3.10.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.version.3-10` |
