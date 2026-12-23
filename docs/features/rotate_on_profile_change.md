---
layout: page
title: Rotate On Profile Change
parent: List of all features
nav_order: 4
grand_parent: Resources
---

# Rotate On Profile Change

## Feature Description

When enabled (`--deployment.feature.rotate-on-profile-change`), a background scan (every minute, in `pkg/handlers/scheduler/profile/rotation.go`) resolves each pod against the current `ArangoProfile` list and evicts pods whose stamped `profiles.arangodb.com/checksum` annotation no longer matches the freshly resolved profile checksum. The admission webhook injects profiles and stamps the checksum only on pod CREATE, so this loop is what propagates later profile edits.

**Why:** Because profiles are applied only at pod creation time, a change to an `ArangoProfile` would never reach already-running pods; their configuration would silently drift from the profile definition.

**Benefits:** Profile changes take effect on running pods by rotating only the pods whose resolved checksum actually drifted, keeping deployments in sync with their profiles without a manual restart.

| Property | Value |
|:--- |:--- |
| Operator version | `1.5.0`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.rotate-on-profile-change` |
