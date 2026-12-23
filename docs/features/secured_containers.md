---
layout: page
title: Secured containers
parent: List of all features
nav_order: 25
grand_parent: Resources
---

# Secured Containers

## Feature Description

Runs the ArangoDB server containers in a hardened security context: a non-root pod/container security context (`RunAsUser` 1000, `RunAsGroup` 2000, `FSGroup` 3000, `RunAsNonRoot` true, `SeccompProfile` RuntimeDefault), a read-only root filesystem, and all Linux capabilities dropped. The shared lifecycle tools volume is mounted read-only in runtime containers (only the `init-lifecycle` init container mounts it read-write). The flag is `--deployment.feature.secured-containers` (disabled by default), and because a read-only root filesystem needs writable scratch space it implicitly enables the dependent `ephemeral-volumes` feature.

**Why:** Running database containers as root with a writable root filesystem and full capabilities widens the blast radius of a compromise and conflicts with hardened/Pod Security Standard environments.

**Benefits:**
- Reduces attack surface by enforcing least-privilege, non-root, read-only, capability-dropped containers.
- Eases compliance with restricted Pod Security Standards and corporate security baselines.

| Property | Value |
|:--- |:--- |
| Operator version | `1.2.31`+ |
| ArangoDB version | `>= 3.8.0` |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Alpha |
| Enabled by default | No |
| Feature flag | `--deployment.feature.secured-containers` |
| Dependencies | [Operator Ephemeral Volumes](ephemeral_volumes.md) |

## Overview

Change Default settings of:

* PodSecurityContext
  * `FSGroup` is set to `3000`
  * `SeccompProfile` type is set to `RuntimeDefault`
* SecurityContext (Container)
  * `RunAsUser` is set to `1000`
  * `RunAsGroup` is set to `2000`
  * `RunAsNonRoot` is set to `true`
  * `ReadOnlyRootFilesystem` is set to `true`
  * `Capabilities.Drop` is set to `["ALL"]`

Additionally, the shared lifecycle volume (mounted at `/lifecycle/tools`) is mounted read-only in all
runtime containers; only the `init-lifecycle` init container, which copies the operator binary into
it, mounts it read-write.

## Dependencies

- [Operator Ephemeral Volumes](ephemeral_volumes.md) should be Enabled and Supported. 

## How to use

To enable this feature use `--deployment.feature.secured-containers` arg, which needs be passed to the operator:

```shell
helm upgrade --install kube-arangodb \
https://github.com/arangodb/kube-arangodb/releases/download/$VER/kube-arangodb-$VER.tgz \
  --set "operator.args={--deployment.feature.secured-containers}"
```