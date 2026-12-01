---
layout: page
title: Random Pod Names
parent: List of all features
nav_order: 11
grand_parent: Resources
---

# Random Pod Names

## Feature Description

When enabled, the operator stops assigning a fixed, spec-hash-derived name to each member Pod and instead sets the Pod's `generateName` (to `<pod-name>-`) so Kubernetes appends a random suffix at creation time. The deterministic spec-hash suffix normally added by `CreatePodSuffix` is also dropped for these members.

**Why:** Fixed, deterministic Pod names can collide or linger when a Pod with the same name is recreated quickly, and in some environments a guaranteed-unique name per creation is preferred.

**Benefits:** Each Pod gets a server-generated unique name, avoiding name-reuse races during rapid recreation and leaving naming to the Kubernetes API server.

| Property | Value |
|:--- |:--- |
| Operator version | `1.4.4`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Alpha |
| Enabled by default | No |
| Feature flag | `--deployment.feature.random-pod-names` |
