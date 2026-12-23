---
layout: page
title: Upgrade Alternative Order
parent: List of all features
nav_order: 66
grand_parent: Resources
---

# Upgrade Alternative Order

## Feature Description

Changes the order of the upgrade: the Coordinators are upgraded before the DBServers. When the feature is enabled it overrides `spec.upgrade.order` of the ArangoDeployment.

**Why:** Some upgrade paths need the Coordinators on the new version first.

**Benefits:** One operator switch applies the Coordinator-first order to every deployment, instead of setting `spec.upgrade.order` on each of them.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.43`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | No |
| Feature flag | `--deployment.feature.upgrade-alternative-order` |
