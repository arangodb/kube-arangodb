---
layout: page
title: Apply Profile All To Init Containers
parent: List of all features
nav_order: 1
grand_parent: Resources
---

# Apply Profile All To Init Containers

## Feature Description

When enabled (`--deployment.feature.apply-profile-all-to-init-containers`), the operator applies the `ArangoProfile` `container.all` (generic) template to a pod's init containers in addition to its regular containers; `pkg/scheduler/render.go` switches from `RenderOnTemplate` to `RenderOnTemplateWithInitContainers`. By default the generic `container.all` template is only rendered onto the normal containers.

**Why:** Init containers would otherwise miss profile-level settings (env vars, volume mounts, resources, security context) that the `container.all` template is meant to apply to every container in the pod, leading to inconsistent configuration.

**Benefits:** Profile-wide container settings are applied uniformly across both init and regular containers, so bootstrap/init steps run with the same environment and constraints as the main workload.

| Property | Value |
|:--- |:--- |
| Operator version | `1.5.0`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.apply-profile-all-to-init-containers` |
