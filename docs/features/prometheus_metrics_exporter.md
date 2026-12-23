---
layout: page
title: Prometheus Metrics Exporter
parent: List of all features
nav_order: 49
grand_parent: Resources
---

# Prometheus Metrics Exporter

## Feature Description

Exposes ArangoDB metrics in Prometheus format so they can be scraped by a monitoring stack. Configured through the deployment `metrics` spec, the operator wires up a metrics endpoint (historically an exporter sidecar, now defaulting to the internal exporter endpoint) and can automatically create a Prometheus Operator `ServiceMonitor` so the targets are discovered and scraped.

**Why:** Running a database cluster needs continuous visibility into its health and performance, and metrics must be published in a format monitoring tools understand.

**Benefits:**
- Native Prometheus-format metrics for ArangoDB members.
- Optional automatic `ServiceMonitor` creation for zero-touch scrape configuration (requires the Prometheus Operator in the cluster).

| Property | Value |
|:--- |:--- |
| Operator version | `0.3.11`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | N/A |
