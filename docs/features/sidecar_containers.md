---
layout: page
title: Sidecar Containers
parent: List of all features
nav_order: 50
grand_parent: Resources
---

# Sidecar Containers

## Feature Description

Lets users attach additional, user-defined containers to ArangoDB member pods by listing them under a server group's `sidecars` field (`ServerGroupSpec.Sidecars`, a standard list of Kubernetes containers). The operator injects these containers into the pods it creates for that group, alongside the ArangoDB server container.

**Why:** Many deployments need co-located helper processes (log shippers, proxies, exporters, agents) running in the same pod as the database server, with shared network and volumes.

**Benefits:**
- Run arbitrary helper containers next to each ArangoDB member using native Kubernetes container specs.
- Enables common sidecar patterns (logging, networking, custom monitoring) without changing the operator.

| Property | Value |
|:--- |:--- |
| Operator version | `0.3.11`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Production |
| Enabled by default | Yes |
| Feature flag | N/A |
