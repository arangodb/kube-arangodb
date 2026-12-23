---
layout: page
title: Upgrade Index Order Issue
parent: List of all features
nav_order: 65
grand_parent: Resources
---

# Upgrade Index Order Issue

## Feature Description

While upgrading from ArangoDB 3.12.2 or 3.12.3 to 3.12.4 or later, changes the default [member upgrade mode](../api/ArangoDeployment.V1.md#specagentsupgrademode) of the DBServers from `inplace` to `rotate`, so the affected indexes are recreated. See [Index Sorting Order Issues](../upgrade/index-sorting-order-issues.md).

**Why:** ArangoDB 3.12.2 and 3.12.3 stored numbers in VelocyPack indexes in a wrong sorting order, which 3.12.4 corrects; the existing indexes have to be rebuilt.

**Benefits:** The upgrade rebuilds the affected indexes without manual steps.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.45`+ |
| ArangoDB version | >= 3.12.2 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.upgrade-index-order-issue` |
