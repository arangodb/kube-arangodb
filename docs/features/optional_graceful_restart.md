---
layout: page
title: Optional Graceful Restart
parent: List of all features
nav_order: 38
grand_parent: Resources
---

# Optional Graceful Restart

## Feature Description

This feature makes the graceful shutdown performed on member restart optional: when enabled, a graceful shutdown that cannot complete (for example due to connection issues reaching the member) is allowed to fail rather than blocking the restart, so the operator falls back to a normal shutdown. It depends on the `graceful-shutdown` feature and is a hidden flag, disabled by default (see `pkg/deployment/features/graceful.go`).

**Why:** If a member is unreachable, a strictly-required graceful shutdown can stall the restart or upgrade indefinitely.

**Benefits:**
- Prevents restarts/upgrades from getting stuck when a member cannot be gracefully drained.
- Keeps reconciliation progressing under connectivity problems while still preferring a graceful shutdown when possible.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.0`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | No |
| Feature flag | `--deployment.feature.optional-graceful-shutdown` |
| Dependencies | [Graceful Restart](graceful_restart.md) |
