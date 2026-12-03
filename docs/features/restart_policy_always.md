---
layout: page
title: Restart Policy Always
parent: List of all features
nav_order: 34
grand_parent: Resources
---

# Restart Policy Always

## Feature Description

When enabled, the operator sets the default Kubernetes pod `restartPolicy` to `Always` (instead of `Never`) for ArangoDB member pods, allowing the kubelet to restart a crashed container in place; a per-group `spec.<group>.restartPolicy` still overrides the default (see `getDefaultRestartPolicy` in `pkg/deployment/resources/pod_inspector_restarts.go`). It is disabled by default.

**Why:** With the default `Never` policy, a crashed arangod container leaves the pod in a failed state until the operator recreates the pod, which is slower than an in-place kubelet restart.

**Benefits:**
- Faster recovery from transient container crashes via kubelet-driven in-place restarts.
- Reduces pod recreation churn for recoverable failures.
- Enable with `--deployment.feature.restart-policy-always`.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.14`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | No |
| Feature flag | `--deployment.feature.restart-policy-always` |
