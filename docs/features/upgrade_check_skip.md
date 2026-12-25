---
layout: page
title: Upgrade Check Skip
parent: List of all features
nav_order: 67
grand_parent: Resources
---

# Upgrade Check Skip

## Feature Description

Lets the operator upgrade a deployment even when its internal upgrade checks do not allow the upgrade (for example an unsupported version jump). Without the feature such an upgrade is not started and an `UpgradeNotAllowed` event is recorded; with it the operator logs a warning and continues.

**Why:** The upgrade checks are conservative, and a supported upgrade path can occasionally be refused.

**Benefits:** An emergency override for an upgrade that is known to be safe. Use it with care: it skips the safety checks for every deployment the operator manages.

| Property | Value |
|:--- |:--- |
| Operator version | `1.4.2`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | No |
| Feature flag | `--deployment.feature.upgrade-check-skip` |
