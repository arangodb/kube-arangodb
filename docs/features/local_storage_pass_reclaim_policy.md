---
layout: page
title: Local Storage Pass Reclaim Policy
parent: List of all features
nav_order: 68
grand_parent: Resources
---

# Local Storage Pass Reclaim Policy

## Feature Description

Makes ArangoLocalStorage create its PersistentVolumes with the reclaim policy of their StorageClass, instead of the hardcoded `Retain`. The volumes carry a cleanup finalizer, and a released volume with the `Delete` policy is cleaned up and removed by the operator.

**Why:** With the hardcoded `Retain` policy, released local volumes stayed behind until they were removed manually.

**Benefits:** Local volumes follow the reclaim policy configured on the StorageClass, like volumes of other provisioners.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.29`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | No |
| Feature flag | `--deployment.feature.local-storage.pass-reclaim-policy` |
