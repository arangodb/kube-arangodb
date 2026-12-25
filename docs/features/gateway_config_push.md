---
layout: page
title: Gateway Config Push
parent: List of all features
nav_order: 60
grand_parent: Resources
---

# Gateway Config Push

## Feature Description

Makes the operator deliver the dynamic gateway (Envoy) configuration by pushing it to the gateway sidecar over ADS (the Envoy aggregated discovery service), instead of the gateway reading it from the mounted ConfigMap. It applies only to a dynamic gateway; a static gateway is always served from the mounted ConfigMap. In push mode the inventory is served inline with the pushed config, and the mounted CDS/LDS ConfigMaps still seed the initial snapshot, so a restarted sidecar serves the last-known-good config.

**Why:** A ConfigMap mount is synced by the kubelet with a delay of up to a minute, so route and cluster changes reached Envoy late and out of order.

**Benefits:** Gateway config changes reach Envoy right after the operator renders them, in one consistent update.

| Property | Value |
|:--- |:--- |
| Operator version | `1.4.6`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.gateway-config-push` |
| Dependencies | [Gateway](gateway.md) |
