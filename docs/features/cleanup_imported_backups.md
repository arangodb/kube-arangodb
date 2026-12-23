---
layout: page
title: Cleanup Imported Backups
parent: List of all features
nav_order: 19
grand_parent: Resources
---

# Cleanup Imported Backups

## Feature Description

When the backup handler reconciles backups that were created outside the operator and imported into Kubernetes as `ArangoBackup` resources, this feature makes it delete those imported `ArangoBackup` objects (skipping any already being deleted, and only acting on resources whose status is marked `Imported`). With the feature disabled the cleanup step is skipped entirely. Disabled by default.

**Why:** Importing externally created backups into Kubernetes can leave behind `ArangoBackup` resources that accumulate and no longer need to be tracked by the operator.

**Benefits:** Automatically removes stale imported `ArangoBackup` resources, keeping the cluster free of leftover backup objects, while leaving the actual backup data and non-imported backups untouched.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.41`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | No |
| Feature flag | `--deployment.feature.backup-cleanup` |
