---
layout: page
title: Operator Internal Metrics Exporter
parent: List of all features
nav_order: 39
grand_parent: Resources
---

# Operator Internal Metrics Exporter

## Feature Description

This flag controlled whether the operator's internal metrics-exporter is used to expose ArangoDB/member metrics. It is now deprecated and hard-wired to `true` (a constant value in `pkg/deployment/features/metrics.go`), so the internal exporter is always active regardless of the flag.

**Why:** Earlier versions relied on a separate sidecar exporter; the functionality was folded into the operator and always enabled, making the toggle unnecessary.

**Benefits:**
- Prometheus metrics are always available without extra configuration.
- The `--deployment.feature.metrics-exporter` flag is deprecated and kept only for backward compatibility; it cannot disable the exporter.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.0`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.metrics-exporter` |
