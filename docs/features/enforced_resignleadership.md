---
layout: page
title: Enforced ResignLeadership
parent: List of all features
nav_order: 22
grand_parent: Resources
---

# Enforced ResignLeadership

## Feature Description

When enabled, the operator issues the `EnforceResignLeadership` action (instead of the plain `ResignLeadership` action) before a DB-Server is restarted, upgraded, or replaced, guaranteeing that all shard leaders are handed off to other servers first. The action also tracks the server's agency reboot ID so it can detect and abort if the server restarts mid-resignation. It is gated by `--deployment.feature.enforced-resign-leadership` and enabled by default.

**Why:** A non-enforced resign can let a DB-Server be taken down while it still holds shard leadership, causing avoidable write unavailability and failover churn during restarts and upgrades.

**Benefits:**
- Minimizes write interruptions when a DB-Server is restarted or upgraded by moving leadership away first.
- Makes rolling upgrades and node maintenance safer and more predictable.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.34`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.enforced-resign-leadership` |
