---
layout: page
title: Disabling of liveness probes
parent: List of all features
nav_order: 47
grand_parent: Resources
---

# Disabling of liveness probes

## Feature Description

Allows operators to turn off the Kubernetes liveness probe that the operator otherwise generates for member pods, per server group. Setting `livenessProbeDisabled: true` in a group's probe spec (`ServerGroupProbesSpec.LivenessProbeDisabled`) makes the operator omit the liveness probe for new pods of that group; the group's readiness and startup probes are controlled by separate fields.

**Why:** In some environments an aggressive liveness probe can restart a server that is slow but still healthy (e.g. during heavy load, recovery, or long-running operations), causing unnecessary disruption.

**Benefits:**
- Fine-grained, per-group control over liveness probing.
- Avoids spurious pod restarts for workloads where liveness checks are counterproductive, while leaving readiness/startup probes intact.

| Property | Value |
|:--- |:--- |
| Operator version | `0.3.11`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | N/A |
