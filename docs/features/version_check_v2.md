---
layout: page
title: Version Check V2
parent: List of all features
nav_order: 26
grand_parent: Resources
---

# Version Check V2

## Feature Description

Adds an operator-driven pre-upgrade version-check init container to Agent, DB-Server, and Single pods, built from the operator image (`ArangodVersionCheckInitContainer`) and parameterized with the target ArangoDB version. When enabled it replaces the v1 approach, which instead ran the arangod binary in an init container with the `--database.check-version` argument. The flag is `--deployment.feature.upgrade-version-check-v2` and it is disabled by default (the v1 `upgrade-version-check` is on by default).

**Why:** Performing the compatibility/version check from an operator-controlled init container gives the operator more control over the check and avoids relying solely on the arangod self-check during upgrades.

**Benefits:**
- Catches version/data-directory incompatibilities before the main server container starts, preventing a bad upgrade from corrupting or failing mid-start.
- Centralizes the version-check logic in the operator image for more consistent, operator-managed upgrade validation.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.31`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production (since 1.5.0) |
| Enabled by default | No |
| Feature flag | `--deployment.feature.upgrade-version-check-v2` |
