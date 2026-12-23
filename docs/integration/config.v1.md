---
layout: page
title: Integration Sidecar Config V1
grand_parent: ArangoDBPlatform
parent: Integration Sidecars
---

# Config V1

Definitions:

- [Service](https://github.com/arangodb/kube-arangodb/blob/1.4.9/integrations/config/v1/definition/config.proto)

Read-only access to configuration files of named modules. Each module is a directory registered with
`--integration.config.v1.module=<name>=<absolute path>`; the service lists the modules and the files in them,
with their size, timestamps and (on request) SHA256 checksums.

| Call | Description |
|---|---|
| `Modules` | Names of the registered modules |
| `ModuleDetails` | Files of a module, optionally with the checksum of the whole module |
| `FileDetails` | Details of one file of a module, optionally with its checksum |

Flags:

| Flag | Description |
|---|---|
| `--integration.config.v1` | Enable the service |
| `--integration.config.v1.module` | Module in the form `<name>=<absolute path>` (repeatable) |

Like every integration service, it also has the `.internal` and `.external` flags that enable it on the internal and the external listener of the integration sidecar.
