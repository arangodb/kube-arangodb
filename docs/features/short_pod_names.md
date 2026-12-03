---
layout: page
title: Short Pod Names
parent: List of all features
nav_order: 37
grand_parent: Resources
---

# Short Pod Names

## Feature Description

When enabled, the operator omits the spec-hash suffix normally appended to member pod names, producing shorter, more stable pod names (see `CreatePodSuffix` in `pkg/deployment/resources/pod_creator.go`, which returns an empty suffix when this feature is on). It is disabled by default.

**Why:** The default pod name includes a hash of the deployment spec, which makes names long and causes them to change when the spec changes; this can collide with Kubernetes name-length limits and complicate tracking.

**Benefits:**
- Shorter pod names that stay within Kubernetes naming limits.
- More predictable, spec-independent pod names.
- Enable with `--deployment.feature.short-pod-names`.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.4`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | No |
| Feature flag | `--deployment.feature.short-pod-names` |
