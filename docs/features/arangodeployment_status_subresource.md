---
layout: page
title: ArangoDeployment Status Subresource
parent: List of all features
nav_order: 2
grand_parent: Resources
---

# ArangoDeployment Status Subresource

## Feature Description

When enabled (`--deployment.feature.enable-arango-deployment-status`), the operator ensures the `/status` subresource is present on the `ArangoDeployment` v1 CRD so status is written through `UpdateStatus`. When disabled, the operator deliberately leaves the storage (v1) version's status subresource exactly as the live CRD ships it — `mirrorStorageStatusSubresource` (`pkg/crd/status_subresource.go`) copies the existing subresource onto the desired spec so the operator neither adds it (if the live CRD lacks it) nor removes it (if the chart already ships it), while still applying every other part of the desired spec.

**Why:** The status subresource splits spec and status writes (preventing status updates from bumping the spec generation and from conflicting with user spec edits), but turning it on/off on an existing cluster is sensitive, so the operator must not silently change it except when explicitly asked.

**Benefits:**
- Opt-in, conflict-free status handling via the Kubernetes status subresource.
- Safe upgrades/downgrades: with the feature off, the operator preserves whatever status-subresource shape the installed CRD already has.

| Property | Value |
|:--- |:--- |
| Operator version | `1.5.0`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | No |
| Feature flag | `--deployment.feature.enable-arango-deployment-status` |
