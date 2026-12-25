---
layout: page
title: Pass Sidecar Debug Options
parent: List of all features
nav_order: 64
grand_parent: Resources
---

# Pass Sidecar Debug Options

## Feature Description

Propagates the `--log.level` options of the operator to the integration sidecar and the internal authorization sidecar of the members. By default these sidecars use their own default log level.

**Why:** Debugging an issue between the operator and the sidecars needed the same log levels on both sides, and setting them on the sidecars required a custom profile.

**Benefits:** One `--log.level` setting on the operator turns on the same logging in the sidecars. Meant for diagnostics only; leave it disabled in normal operation.

| Property | Value |
|:--- |:--- |
| Operator version | `1.4.9`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | No |
| Feature flag | `--deployment.feature.pass-sidecar-debug-options` |
