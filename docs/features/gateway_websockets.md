---
layout: page
title: Gateway WebSockets
parent: List of all features
nav_order: 61
grand_parent: Resources
---

# Gateway WebSockets

## Feature Description

Enables WebSocket upgrades over HTTP/2 (RFC 8441 Extended CONNECT) on the downstream listener of the gateway. WebSocket upgrades over HTTP/1.1 are not affected by this switch.

**Why:** Clients that talk HTTP/2 to the gateway could not open WebSockets to routes behind it.

**Benefits:** WebSocket routes (ArangoRoute `options.upgrade`) work for HTTP/2 clients as well as HTTP/1.1 clients.

| Property | Value |
|:--- |:--- |
| Operator version | `1.4.5`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.gateway-websockets` |
| Dependencies | [Gateway](gateway.md) |
