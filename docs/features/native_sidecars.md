---
layout: page
title: Native Sidecars
parent: List of all features
nav_order: 58
grand_parent: Resources
---

# Native Sidecars

## Feature Description

When enabled (`--deployment.feature.native-sidecars`, Kubernetes 1.29+), the operator injects the metrics exporter and the integration (central-services) sidecars of an ArangoDB member pod as Kubernetes native sidecars — init containers with the `Always` container restart policy — instead of regular containers (`GetSidecars` in `pkg/deployment/resources/pod_creator_arangod.go`). The integration sidecar additionally receives a startup probe (reusing its gRPC readiness check), so the kubelet starts the ArangoDB container only once the integration sidecar is ready; the exporter, which only scrapes ArangoDB, keeps running as a native sidecar but gets no startup probe so ArangoDB never waits on it.

The feature declares a Kubernetes version constraint (`>= 1.29.0`, where native sidecar containers are beta and enabled by default) and is gated on the discovered cluster version via the dedicated `SupportedKubernetesVersion` check; on an unknown or older cluster version it stays off and the sidecars remain regular containers.

When the feature is active, the kubelet manages the sidecar lifecycle (ordered shutdown around the main container), so the operator's custom shutdown integration is redundant: its ArangoProfile (`shutdown`) is not rendered (`EnsureArangoProfiles` in `pkg/deployment/resources/arango_profiles.go`). When the feature is inactive, the shutdown integration is rendered exactly as before, so the non-native path keeps its ordered-shutdown behaviour.

**Why:** As regular containers, the integration sidecar has no startup ordering relative to arangod, so arangod can start (and attempt central-services/authorization calls) before the sidecar is serving; and on pod termination regular sidecars are not guaranteed to outlive the main container. Native sidecars give the sidecars a defined lifecycle around the main container.

**Benefits:**
- The ArangoDB container starts only after the integration sidecar's startup probe succeeds, removing a startup race against central services.
- The sidecars run for the full lifetime of the main container (including during its startup and shutdown), with the kubelet restarting them in place.
- Enable with `--deployment.feature.native-sidecars` on Kubernetes 1.29+.

| Property | Value |
|:--- |:--- |
| Operator version | `1.5.0`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | >= 1.29.0 |
| Edition | Community, Enterprise |
| State | Alpha |
| Enabled by default | No |
| Feature flag | `--deployment.feature.native-sidecars` |
