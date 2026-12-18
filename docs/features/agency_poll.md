---
layout: page
title: Agency Poll
parent: List of all features
nav_order: 28
grand_parent: Resources
---

# Agency Poll

## Feature Description

Switches the operator's agency state loader to a poll-based applier (`poll.NewAgencyApplier`, via `NewAgencyPollStateLoader`) that incrementally applies the Agency's poll log, instead of the simple loader that re-reads the full agency state each time. The flag is `--deployment.feature.agency-poll`, enabled by default, and it requires the Enterprise operator (`operatorEnterpriseRequired`).

**Why:** Repeatedly loading the entire agency state is expensive and scales poorly on large clusters with a big, frequently changing agency; polling only applies the changes.

**Benefits:**
- Reduces load on the Agency and the operator by consuming incremental poll updates rather than full-state reads.
- Provides more efficient, up-to-date agency state tracking for the operator's reconciliation.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.30`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.agency-poll` |
