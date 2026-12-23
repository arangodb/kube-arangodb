---
layout: page
title: Gateway Default HTTP2
parent: List of all features
nav_order: 62
grand_parent: Resources
---

# Gateway Default HTTP2

## Feature Description

Makes the gateway use HTTP/2 for its default upstream, the ArangoDB servers behind the gateway. When disabled the gateway talks HTTP/1.1 to ArangoDB.

**Why:** HTTP/1.1 needs one connection per in-flight request, so a busy gateway opened many connections to ArangoDB.

**Benefits:** Requests to ArangoDB are multiplexed over fewer connections. Disable it only if HTTP/2 between the gateway and ArangoDB has to be avoided.

| Property | Value |
|:--- |:--- |
| Operator version | `1.4.4`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.gateway-default-http2` |
| Dependencies | [Gateway](gateway.md) |
