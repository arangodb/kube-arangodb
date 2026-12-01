---
layout: page
title: Operator Ephemeral Volumes
parent: List of all features
nav_order: 27
grand_parent: Resources
---

# Operator Ephemeral Volumes

## Feature Description

Adds two `EmptyDir` (ephemeral) volumes to ArangoDB pods: `ephemeral-apps` mounted at `/ephemeral/app` and passed to arangod via `--javascript.app-path`, and `ephemeral-tmp` mounted at `/ephemeral/tmp` and passed via `--temp.path`. This moves the writable app and temp directories off the root filesystem. The feature is gated by `--deployment.feature.ephemeral-volumes` (disabled by default) and is a prerequisite for the secured-containers feature.

**Why:** arangod needs writable locations for its JavaScript app path and temporary files; without dedicated volumes those writes land on the container root filesystem, which blocks running with a read-only root filesystem.

**Benefits:**
- Enables a read-only root filesystem (via PodSecurityContext) by redirecting writable paths to ephemeral volumes.
- Keeps transient app/temp data on pod-scoped storage that is cleaned up with the pod, supporting a more hardened container setup.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.31`+ |
| ArangoDB version | `>= 3.8.0` |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Beta |
| Enabled by default | No |
| Feature flag | `--deployment.feature.ephemeral-volumes` |

## Overview

Operator add 2 EmptyDir mounts to the ArangoDB Pods:

- `ephemeral-apps` which is mounted under `/ephemeral/app` and passed to the ArangoDB process via `--javascript.app-path` arg
- `ephemeral-tmp` which is mounted under `/ephemeral/tmp` and passed to the ArangoDB process via `--temp.path` arg

This adds possibility to enable ReadOnly FileSystem via PodSecurityContext configuration.

## How to use

To enable this feature use `--deployment.feature.ephemeral-volumes` arg, which needs be passed to the operator:

```shell
helm upgrade --install kube-arangodb \
https://github.com/arangodb/kube-arangodb/releases/download/$VER/kube-arangodb-$VER.tgz \
  --set "operator.args={--deployment.feature.ephemeral-volumes}"
```