---
layout: page
title: Create backups asynchronously
parent: List of all features
nav_order: 21
grand_parent: Resources
---

# Create backups asynchronously

## Feature Description

When enabled, the operator creates `ArangoBackup` resources through the asynchronous ArangoDB backup API (`CreateAsync`), polling the returned job ID until completion, instead of issuing a single blocking `Create` call that must finish within one request. The feature is controlled by `--deployment.feature.async-backup-creation` and is enabled by default.

**Why:** Large backups can take longer than the operator's synchronous request timeout, causing the blocking `Create` call to fail or stall the backup handler even though the backup itself would eventually succeed.

**Benefits:**
- Avoids request timeouts and backup failures on big datasets.
- Keeps the operator's backup reconciliation non-blocking, so it stays responsive while a backup runs in the background.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.35`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.async-backup-creation` |
