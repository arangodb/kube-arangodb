---
layout: page
has_children: true
title: Integration Sidecars
parent: ArangoDBPlatform
nav_order: 2
---

# Integration 

## Sidecar

### Resource Types

Integration Sidecar is supported in a basic resources managed by Kubernetes:

- Pod

To enable integrations for specific deployment label needs to be defined:

```yaml
metadata:
  labels:
    profiles.arangodb.com/deployment: << deployment name >>
```

### Webhooks

When Webhook support is enabled Integration Sidecar is supported in Kubernetes Pod resources.

To inject integration sidecar for specific deployment label needs to be defined:

```yaml
apiVersion: v1
kind: Pod
metadata:
  labels:
    profiles.arangodb.com/deployment: << deployment name >>
```

### Arango Token

Enables the token in the all Containers and InitContainers in the Pod.

Label can be on the ServiceAccount or Pod.

Pod:
```yaml
apiVersion: v1
kind: Pod
metadata:
  labels:
    profiles.arangodb.com/deployment: << deployment name >>
    permissions.arangodb.com/token: << ArangoPermissionToken name >>
```

ServiceAccount:
```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: sa
  labels:
    permissions.arangodb.com/token: << ArangoPermissionToken name >>

---

apiVersion: v1
kind: Pod
metadata:
  labels:
    profiles.arangodb.com/deployment: << deployment name >>
spec:
  serviceAccountName: sa
```

### Integrations

To enable integration in specific version, labels needs to be added:

```yaml
metadata:
  labels:
    profiles.arangodb.com/deployment: << deployment name >>
    integration.profiles.arangodb.com/<< integration name >>: << integration version >>
```

#### [Authentication V1](./integration/authentication.v1.md)

Authentication Integration Sidecar

To enable:

```yaml
metadata:
  labels:
    profiles.arangodb.com/deployment: << deployment name >>
    integration.profiles.arangodb.com/authn: v1
```

#### [Scheduler V2](./integration/scheduler.v2.md)

Scheduler Integration Sidecar

To enable:

```yaml
metadata:
  labels:
    profiles.arangodb.com/deployment: << deployment name >>
    integration.profiles.arangodb.com/sched: v2
```

#### [Storage V2](./integration/storage.v2.md)

Storage Integration Sidecar

To enable:

```yaml
metadata:
  labels:
    profiles.arangodb.com/deployment: << deployment name >>
    integration.profiles.arangodb.com/storage: v2
```

#### [Shutdown V1](./integration/shutdown.v1.md)

Shutdown Integration Sidecar

To enable:

```yaml
metadata:
  labels:
    profiles.arangodb.com/deployment: << deployment name >>
    integration.profiles.arangodb.com/shutdown: v1
```

#### [Meta V1](./integration/meta.v1.md)

Meta Integration Sidecar

To enable:

```yaml
metadata:
  labels:
    profiles.arangodb.com/deployment: << deployment name >>
    integration.profiles.arangodb.com/meta: v1
```

#### [Events V1](./integration/events.v1.md)

Events Integration Sidecar

To enable:

```yaml
metadata:
  labels:
    profiles.arangodb.com/deployment: << deployment name >>
    integration.profiles.arangodb.com/events: v1
```

#### [Authorization V1](./integration/authorization.v1.md)

Authorization Integration Sidecar (ArangoPlatform RBAC)

To enable:

```yaml
metadata:
  labels:
    profiles.arangodb.com/deployment: << deployment name >>
    integration.profiles.arangodb.com/authz: v1
```

#### [Authorization V0](./integration/authorization.v0.md)

Legacy Authorization Integration Sidecar (allows every request)

To enable:

```yaml
metadata:
  labels:
    profiles.arangodb.com/deployment: << deployment name >>
    integration.profiles.arangodb.com/authz: v0
```

#### [Scheduler V1](./integration/scheduler.v1.md)

Scheduler resources Integration Sidecar

To enable:

```yaml
metadata:
  labels:
    profiles.arangodb.com/deployment: << deployment name >>
    integration.profiles.arangodb.com/sched: v1
```

#### [Envoy Auth V3](./integration/envoy.auth.v3.md)

Envoy external authorization Integration Sidecar

To enable:

```yaml
metadata:
  labels:
    profiles.arangodb.com/deployment: << deployment name >>
    integration.profiles.arangodb.com/envoy: v3
```

#### [Link V1](./integration/link.v1.md)

Platform Link Integration Sidecar

To enable:

```yaml
metadata:
  labels:
    profiles.arangodb.com/deployment: << deployment name >>
    integration.profiles.arangodb.com/link: v1
```

#### [Debug Output V1](./integration/debug-output.v1.md)

Uploads the debug output directory on shutdown

To enable:

```yaml
metadata:
  labels:
    profiles.arangodb.com/deployment: << deployment name >>
    integration.profiles.arangodb.com/shutdown: v1
    shutdown.integration.profiles.arangodb.com/debug: enabled
```

#### [Envoy Config V1](./integration/envoy.config.v1.md)

Gateway sidecar control channel, enabled by the operator in the gateway

#### [Config V1](./integration/config.v1.md)

Read-only access to configuration modules, enabled with `--integration.config.v1`

### Envs

#### INTEGRATION_API_ADDRESS

Integration Service API Address

Example: `localhost:1234`

#### INTEGRATION_API_UNIX

Integration Service API Unix Handler File Address

Example: `/var/run/sidecar/socket/api.sock`

#### INTEGRATION_SERVICE_ADDRESS

Integration Service API Address

Example: `localhost:1234`

#### INTEGRATION_HTTP_ADDRESS

Integration Service HTTP Address

Example: `localhost:1234`

#### INTEGRATION_HTTP_UNIX

Integration Service HTTP Unix Handler File Address

Example: `/var/run/sidecar/socket/http.sock`

#### INTEGRATION_HTTP_ADDRESS_FULL

Integration Service HTTP Address with protocol

Example: `http://localhost:1234`

#### INTEGRATION_AUTHENTICATION_MODE

Deployment authentication mode. One of `None` (disabled), `Native` (ArangoDB JWT) or `SSO` (Gateway OpenID).

Example: `Native`

#### INTEGRATION_AUTHORIZATION_MODE

Effective deployment authorization mode. One of `None`, `Native` or `RBAC` (`RBAC` when enforced by the platform gateway).

Example: `Native`

#### INTEGRATION_AUTHORIZATION_MODE_COREDB

Authorization mode enforced by the ArangoDB core. One of `None`, `Native` or `RBAC`. `RBAC` is reported only when the `rbac-coredb` feature enables core-level enforcement (arangod `--server.external-rbac-service`); otherwise RBAC is applied upstream by the platform gateway and the core reports `Native` (or `None` when authentication is disabled).

Example: `Native`

#### CENTRAL_INTEGRATION_API_ADDRESS

Integration Service API Address via the Serving Sidecar

Example: `localhost:1234`

#### CENTRAL_INTEGRATION_HTTP_ADDRESS

Integration Service HTTP Address via the Serving Sidecar

Example: `localhost:1234`

#### CENTRAL_INTEGRATION_HTTP_ADDRESS_FULL

Integration Service HTTP Address via the Serving Sidecar with protocol

Example: `http://localhost:1234`

#### ARANGO_DEPLOYMENT_NAME

ArangoDeployment name.

Example: `deployment`

#### ARANGO_DEPLOYMENT_ENDPOINT / ARANGODB_ENDPOINT

HTTP/S Endpoint of the ArangoDeployment Internal Service.

Example: `https://deployment.default.svc:8529`

#### ARANGO_TOKEN (optional)

Optional path to the ArangoToken mounted into the Pod.

File is updated in the runtime, with short, predefined, TTL.

Example: `/var/run/secrets/arango/token/token`

#### ARANGO_DEPLOYMENT_CA (optional)

Path to the CA in the PEM format. If not set, TLS is disabled.

Example: `/etc/deployment-int/ca/ca.pem`

#### KUBERNETES_NAMESPACE

Kubernetes Namespace.

Example: `default`

#### KUBERNETES_POD_NAME

Kubernetes Pod Name.

Example: `example`

#### KUBERNETES_POD_IP

Kubernetes Pod IP.

Example: `127.0.0.1`

#### KUBERNETES_SERVICE_ACCOUNT

Kubernetes Service Account mounted for the Pod.

Example: `sa-example`

#### CONTAINER_CPU_REQUESTS

Kubernetes Pod Container CPU Requests (1000 = 1CPU).

Example: `500`

#### CONTAINER_MEMORY_REQUESTS

Kubernetes Pod Container Memory Requests in Megabytes.

Example: `128`

#### CONTAINER_CPU_LIMITS

Kubernetes Pod Container CPU Limits (1000 = 1CPU).

Example: `500`

#### CONTAINER_MEMORY_LIMITS

Kubernetes Pod Container Memory Limits in Megabytes.

Example: `128`

