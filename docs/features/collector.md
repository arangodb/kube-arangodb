---
layout: page
title: Collector
parent: List of all features
nav_order: 63
grand_parent: Resources
---

# Collector

## Feature Description

Adds the collector `postStart` lifecycle hook to the ArangoDB members (and the gateway). When a member starts, the hook writes a startup event with the member startup values (such as the node and Pod identity) into the central `_events` collection, through the database client service. The License Manager inventory reads these events as the `member.startup` items. The hook runs detached and retries, so it never blocks the start of a member.

**Why:** The License Manager inventory needs to know where and how each member was started, which is not visible from the ArangoDB API.

**Benefits:** Member startup values are part of the inventory without any manual collection. Disable it to drop the lifecycle hook from the members.

| Property | Value |
|:--- |:--- |
| Operator version | `1.4.5`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.collector` |
