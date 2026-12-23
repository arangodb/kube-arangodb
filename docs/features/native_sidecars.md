---
layout: page
title: Native Sidecars
parent: List of all features
nav_order: 58
grand_parent: Resources
---

# Native Sidecars

## Feature Description

When enabled (`--deployment.feature.native-sidecars`, Kubernetes 1.29+), the operator injects the metrics exporter and the integration (central-services) sidecars of an ArangoDB member pod as Kubernetes native sidecars — init containers with the `Always` container restart policy — instead of regular containers (`GetSidecars` in `pkg/deployment/resources/pod_creator_arangod.go`). The kubelet starts each native sidecar before the ArangoDB container and tears it down after it. Neither sidecar carries a startup probe, so ArangoDB's start is not gated on them: the integration sidecar's readiness depends on streaming authorization data from ArangoDB, so gating ArangoDB on it would deadlock; the exporter only scrapes ArangoDB, so ArangoDB must never wait on it either. Both sidecars keep their readiness/liveness probes for pod readiness and self-healing.

The feature declares a Kubernetes version constraint (`>= 1.29.0`, where native sidecar containers are beta and enabled by default) and is gated on the discovered cluster version via the dedicated `SupportedKubernetesVersion` check; on an unknown or older cluster version it stays off and the sidecars remain regular containers.

When the feature is active, the kubelet manages the sidecar lifecycle (ordered shutdown around the main container), so the operator's custom shutdown integration is redundant: its ArangoProfile (`shutdown`) is not rendered (`EnsureArangoProfiles` in `pkg/deployment/resources/arango_profiles.go`). When the feature is inactive, the shutdown integration is rendered exactly as before, so the non-native path keeps its ordered-shutdown behaviour.

**Why:** As regular containers, the sidecars have no lifecycle ordering relative to arangod: on pod termination they are not guaranteed to outlive the main container, so a sidecar can stop before arangod finishes shutting down. Native sidecars give the sidecars a defined lifecycle around the main container (started before, torn down after).

**Benefits:**
- The sidecars run for the full lifetime of the main container (including during its startup and shutdown), with the kubelet restarting them in place.
- A Kubernetes Job whose pod carries an integration sidecar completes once its main container exits, because the kubelet terminates the native sidecar afterwards (a regular sidecar would keep the pod running forever).
- Enabled by default (takes effect on Kubernetes 1.29+); disable with `--deployment.feature.native-sidecars=false`.

| Property | Value |
|:--- |:--- |
| Operator version | `1.5.0`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | >= 1.29.0 |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.native-sidecars` |
