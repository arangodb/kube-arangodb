---
layout: page
title: Member Maintenance Support
parent: List of all features
nav_order: 54
grand_parent: Resources
---

# Member Maintenance Support

## Feature Description

Puts an individual ArangoDB member into server-level maintenance mode before a planned operation (such as a restart or rotation) and takes it out afterward, via the operator's `EnableMemberMaintenance`/`DisableMemberMaintenance` actions which call the arangod maintenance endpoint (`mode: maintenance`/`normal`) with a bounded timeout (default 15 minutes).

**Why:** During a planned member restart, the supervision/Agency would otherwise react to the member going away and start unnecessary failover or shard-movement jobs.

**Benefits:**
- Avoids spurious failover and shard reassignment during planned restarts, keeping maintenance operations smooth.
- Automatic timeout ensures a member cannot be left stuck in maintenance if the operator is interrupted.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.25`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | N/A |
