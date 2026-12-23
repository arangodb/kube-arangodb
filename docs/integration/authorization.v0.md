---
layout: page
title: Integration Sidecar Authorization V0
grand_parent: ArangoDBPlatform
parent: Integration Sidecars
---

# Authorization V0

Definitions:

- [Service](https://github.com/arangodb/kube-arangodb/blob/1.4.9/integrations/authorization/v0/definition/definition.proto)

The legacy authorization API with a single `Can` call. It allows every request; it is kept for clients that
still call it. Use [Authorization V1](authorization.v1.md), which evaluates the ArangoPlatform RBAC policies.

Flags:

| Flag | Description |
|---|---|
| `--integration.authorization.v0` | Enable the service |

Like every integration service, it also has the `.internal` and `.external` flags that enable it on the internal and the external listener of the integration sidecar.
