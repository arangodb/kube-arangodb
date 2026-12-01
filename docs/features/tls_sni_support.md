---
layout: page
title: TLS SNI Support
parent: List of all features
nav_order: 45
grand_parent: Resources
---

# TLS SNI Support

## Feature Description

Lets a deployment serve different TLS certificates based on the Server Name Indication (SNI) hostname presented by the client. The deployment's `tls.sni.mapping` maps a Kubernetes secret (holding a TLS keyfile) to a list of domain names, and the operator applies them to the ArangoDB server's `--ssl.server-name-indication` configuration, reconciling changes at runtime through an `UpdateTLSSNI` action. The feature is defined as `tls-sni` ("TLS SNI Support"), is Enterprise-only, and is enabled by default.

**Why:** A single endpoint often needs to present distinct certificates for multiple hostnames/tenants, which a single server certificate cannot do.

**Benefits:**
- Host-based certificate selection for multiple domains on one deployment.
- SNI certificate mappings can be updated at runtime, without recreating pods.

| Property | Value |
|:--- |:--- |
| Operator version | `1.0.3`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | `--deployment.feature.tls-sni` |
