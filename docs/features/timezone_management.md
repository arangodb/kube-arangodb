---
layout: page
title: Timezone Management
parent: List of all features
nav_order: 33
grand_parent: Resources
---

# Timezone Management

## Feature Description

When enabled, the operator provisions and maintains a per-deployment timezone `Secret` and mounts it into member pods as `/etc/localtime` and `/etc/timezone` (read-only), so containers run with a managed timezone rather than the image default (see `pkg/deployment/pod/timezone.go` and the timezone reconcile plan/action). It is disabled by default.

**Why:** Container images typically default to UTC, and ArangoDB pods otherwise have no consistent, operator-managed way to set a timezone across the deployment.

**Benefits:**
- Centrally manages the timezone for all member pods via a single operator-maintained secret.
- Produces consistent local timestamps/logging without baking a timezone into custom images.
- Enable with `--deployment.feature.timezone-management`.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.16`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | No |
| Feature flag | `--deployment.feature.timezone-management` |
