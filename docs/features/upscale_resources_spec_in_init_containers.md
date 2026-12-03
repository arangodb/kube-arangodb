---
layout: page
title: Upscale resources spec in init containers
parent: List of all features
nav_order: 20
grand_parent: Resources
---

# Upscale resources spec in init containers

## Feature Description

When rendering a member Pod, the operator applies the main (ArangoDB) container's resource requirements to the built-in, operator-added init containers, raising each reserved init container's requests/limits so they are at least as high as the main container's (only increasing, never lowering) via `UpscaleContainerResourceRequirements`. It affects only init containers added by the operator (reserved names), not user-supplied ones. Enabled by default.

**Why:** Operator-injected init containers without adequate resource specs can be under-provisioned or rejected by resource-quota / LimitRange policies that require requests and limits to be set.

**Benefits:** Ensures built-in init containers inherit sufficient resource requests/limits from the main container, improving scheduling reliability and compatibility with namespace resource policies without manual configuration.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.36`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.init-containers-upscale-resources` |
