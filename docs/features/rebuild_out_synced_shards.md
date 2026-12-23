---
layout: page
title: Force rebuild out-synced Shards with broken Merkle Tree
parent: List of all features
nav_order: 30
grand_parent: Resources
---

# Force rebuild out-synced Shards with broken Merkle Tree

## Feature Description

Detects shards that remain permanently out of sync because a leader and follower disagree on document counts (a broken Merkle tree) and forces a rebuild of those shards through the internal DB-Server API. It is tuned by `--timeout.shard-rebuild` (how long an out-synced shard waits before a rebuild is triggered, default 60m) and `--timeout.shard-rebuild-retry` (retry interval, default 60m). The flag is `--deployment.feature.force-rebuild-out-synced-shards`, hidden and disabled by default, and targets a known bug in ArangoDB versions below 3.9.11 / 3.10.6.

**Why:** During DB-Server restarts and upgrades, affected ArangoDB versions could leave a shard's leader and follower unable to reconcile, so they retry syncing forever and the shard never becomes healthy.

**Benefits:**
- Breaks the infinite out-of-sync retry loop by forcing a clean shard rebuild.
- Restores shard replication health after restarts/upgrades on affected versions — to be used only when the operator understands the risks of a forced rebuild.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.27`+ |
| ArangoDB version | `>= 3.8.0` |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | No |
| Feature flag | `--deployment.feature.force-rebuild-out-synced-shards` |

## Overview

Right now during DBServer restart (so also during the upgrade) we can face an issue with out-synced shards.

This is known problem and occurs when Leader and Follower disagree on the number of documents in a shard, 
they will not be able to get in sync, and retry forever.

This feature is designed to solve this problem by forcing rebuild of out-synced shards with broken Merkle Tree, 
by using internal DBServer API.

This fix is addressed to the ArangoDB versions lower then: 3.10.6 and 3.9.11.

## How to use

This feature is disabled by default. 
- To enable it use `--deployment.feature.force-rebuild-out-synced-shards` arg, which needs be passed to the operator.
- Optionally we can override default timeouts by attaching following args to the operator:
  - `--timeout.shard-rebuild {duration}` - timeout after which particular out-synced shard is considered as failed and rebuild is triggered (default 60m0s)
  - `--timeout.shard-rebuild-retry {duration}` - timeout after which rebuild shards retry flow is triggered (default 60m0s)

Here is the example `helm` command which enables this feature and sets shard-rebuild timeout to 10 minutes:
```shell
helm upgrade --install kube-arangodb \
https://github.com/arangodb/kube-arangodb/releases/download/$VER/kube-arangodb-$VER.tgz \
  --set "operator.args={--deployment.feature.force-rebuild-out-synced-shards,--timeout.shard-rebuild=10m}"
```
