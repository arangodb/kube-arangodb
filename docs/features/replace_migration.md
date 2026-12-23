---
layout: page
title: Replace Migration
parent: List of all features
nav_order: 12
grand_parent: Resources
---

# Replace Migration

## Feature Description

Controls the `MigrateMember` reconcile action used during DBServer member replacement: when enabled, the operator drives a direct shard migration from the old (source) DBServer to the newly added one, checking progress via the agency cache before completing. When disabled, the action is a no-op and returns immediately. It applies only to the `DBServers` group. This feature is enabled by default.

**Why:** Replacing a DBServer otherwise relies on generic rebalancing to move data onto the new member, which is slower and less direct.

**Benefits:** Shards are moved straight to the replacement server, making member replacement faster and more predictable, with the operator tracking migration progress through the agency.

| Property | Value |
|:--- |:--- |
| Operator version | `1.4.4`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Alpha |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.replace-migration` |
