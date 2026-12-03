---
layout: page
title: Restore defaults from last accepted state of deployment
parent: List of all features
nav_order: 31
grand_parent: Resources
---

# Restore defaults from last accepted state of deployment

## Feature Description

When enabled (the default), the operator restores default field values from the last accepted state of the `ArangoDeployment` spec, so fields a user clears or omits are put back to their previously resolved defaults instead of being reset to zero values. The logic runs when the operator accepts and normalizes an incoming spec in `pkg/deployment/deployment.go`.

**Why:** An `ArangoDeployment` has many optional fields that resolve to defaults; if a user removes such a field (for example `spec.dbservers`), the operator would otherwise treat it as an explicit change and potentially trigger unwanted reconciliation.

**Benefits:**
- Preserves effective configuration across spec edits, avoiding accidental drops of previously defaulted values.
- Reduces spurious changes and reconciliation churn caused by omitted fields.
- Disable with `--deployment.feature.deployment-spec-defaults-restore=false` if you want omitted fields to always revert to raw defaults.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.25`+ |
| ArangoDB version | `>= 3.8.0` |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Beta |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.deployment-spec-defaults-restore` |

## Overview

ArangoDeployment has a lot of fields, which have default values.
If `--deployment.feature.deployment-spec-defaults-restore` is enabled (which is by default),
then the operator will restore the default values from the last accepted state of the deployment.

E.g., if user removes the `spec.dbservers` field from the deployment,
then the operator will restore the default value of this field back.

## How to use

To disable this feature use `--deployment.feature.deployment-spec-defaults-restore=false` arg, which needs be passed to the operator:

```shell
helm upgrade --install kube-arangodb \
https://github.com/arangodb/kube-arangodb/releases/download/$VER/kube-arangodb-$VER.tgz \
  --set "operator.args={--deployment.feature.deployment-spec-defaults-restore=false}"
```
