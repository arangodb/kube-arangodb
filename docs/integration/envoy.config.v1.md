---
layout: page
title: Integration Sidecar Envoy Config V1
grand_parent: ArangoDBPlatform
parent: Integration Sidecars
---

# Envoy Config V1

Definitions:

- [Service](https://github.com/arangodb/kube-arangodb/blob/1.4.9/integrations/envoy/config/v1/definition/config.proto)

The control channel of the gateway sidecar. With the [Gateway Config Push](../features/gateway_config_push.md)
feature the operator pushes the dynamic gateway (Envoy) configuration through this service, and the sidecar
serves it to Envoy over ADS.

| Call | Description |
|---|---|
| `Push` | Replace the dynamic configuration served to Envoy |
| `Status` | Report the configuration currently served |
| `Activity` | Report the per-route activity, used for route telemetry |

`Push` and `Activity` are restricted to the operator: the external listener requires a superuser (server) token
signed with the cluster JWT secret.

The service runs in the gateway sidecar of the deployment; the operator enables and configures it there.

Flags:

| Flag | Description |
|---|---|
| `--integration.envoy.config.v1` | Enable the service |

Like every integration service, it also has the `.internal` and `.external` flags that enable it on the internal and the external listener of the integration sidecar.
