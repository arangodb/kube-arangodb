---
layout: page
title: Version Check
parent: List of all features
nav_order: 32
grand_parent: Resources
---

# Version Check

## Feature Description

When enabled (the default), the operator adds the `--database.check-version=true` argument to the Agents, DBServers, and Single server groups so arangod validates the on-disk data directory against the server binary version before the deployment proceeds (see `pkg/deployment/pod/upgrade_version_check.go`). This acts as a pre-start version check that blocks incompatible version transitions.

**Why:** Starting a new ArangoDB binary against a data directory written by an incompatible version (for example an unsupported downgrade) can corrupt or fail to open the database; the check catches this early.

**Benefits:**
- Detects unsupported upgrades/downgrades before the server runs against existing data.
- Protects data integrity during image version changes.
- Controlled via `--deployment.feature.upgrade-version-check`.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.23`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.upgrade-version-check` |
