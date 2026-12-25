---
layout: page
title: Integration Sidecar Debug Output V1
grand_parent: ArangoDBPlatform
parent: Integration Sidecars
---

# Debug Output V1

A handler without an API: when the integration sidecar shuts down, it uploads the content of the debug
output directory of the Pod to the [Storage V2](storage.v2.md) integration, so debug files written by the
application survive the Pod.

To enable it together with the [Shutdown V1](shutdown.v1.md) integration:

```yaml
metadata:
  labels:
    profiles.arangodb.com/deployment: << deployment name >>
    integration.profiles.arangodb.com/shutdown: v1
    shutdown.integration.profiles.arangodb.com/debug: enabled
```

Flags:

| Flag | Description |
|---|---|
| `--integration.debug-output.v1` | Enable the handler |
| `--integration.debug-output.v1.path` | Debug output directory (default `/debug`) |
| `--integration.debug-output.v1.timeout` | Timeout of the upload on shutdown (default `1m`) |

