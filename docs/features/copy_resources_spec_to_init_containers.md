---
layout: page
title: Copy resources spec to init containers
parent: List of all features
nav_order: 23
grand_parent: Resources
---

# Copy resources spec to init containers

## Feature Description

When enabled, the operator copies the main ArangoDB container's CPU/memory resource requests and limits onto the built-in init containers that it generates (e.g. lifecycle, version-check, upgrade) whenever those init containers do not already declare their own resources. A companion gate (`init-containers-upscale-resources`) additionally raises any init-container resources that are set but lower than the main container's. The feature flag is `--deployment.feature.init-containers-copy-resources` and it is enabled by default.

**Why:** Init containers without explicit resources can be scheduled or throttled inconsistently with the main server, and strict clusters with ResourceQuota/LimitRange or QoS requirements may reject pods whose containers lack resource specifications.

**Benefits:**
- Ensures operator-generated init containers inherit sensible resource settings automatically.
- Improves scheduling consistency and compatibility with quota/limit-enforcing namespaces without manual per-init-container configuration.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.33`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.init-containers-copy-resources` |
