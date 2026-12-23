---
layout: page
title: Backup Policy Until Propagation
parent: List of all features
nav_order: 6
grand_parent: Resources
---

# Backup Policy Until Propagation

## Feature Description

When enabled (`--deployment.feature.backup-policy-until-propagation`, on by default), the `ArangoBackupPolicy` handler sets the created `ArangoBackup`'s `spec.backoff.until` to the policy's next scheduled time (`pkg/handlers/policy/handler.go`), but only when no explicit backoff / `maxIterations` is already configured on the backup. This bounds how long a given scheduled backup keeps retrying.

**Why:** Without an `until` bound, a failing scheduled backup could keep retrying past the point where the next scheduled backup is already due, piling up overlapping retries.

**Benefits:** Each scheduled backup automatically stops retrying once the next run is due, avoiding wasted/overlapping retry work while leaving explicitly configured backoff settings untouched.

| Property | Value |
|:--- |:--- |
| Operator version | `1.4.4`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Alpha |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.backup-policy-until-propagation` |
