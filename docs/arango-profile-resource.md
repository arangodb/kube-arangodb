---
layout: page
parent: Custom resources overview
title: ArangoProfile
grand_parent: Resources
---

# ArangoProfile Custom Resource

[Full CustomResourceDefinition reference ->](./api/ArangoProfile.V1.md)

ArangoProfile is Production ready since 1.5.0, served as `scheduler.arangodb.com/v1`. The `v1alpha1` and `v1beta1`
versions are deprecated: they are still served, but every request to them returns a deprecation warning, so move
your manifests to `apiVersion: scheduler.arangodb.com/v1`.

# Integration

## Enablement

In order to enable Injection one of the two Labels needs to be present on Pod:

- `profiles.arangodb.com/apply` with any value
- `profiles.arangodb.com/deployment` with value set to the existing Deployment name

## Injection

### Selector

Using [Selector](./api/ArangoProfile.V1.md) `.spec.selectors.label` you can select which profiles are going to be applied on the Pod.

To not match any pod:
```yaml
apiVersion: scheduler.arangodb.com/v1
kind: ArangoProfile
metadata:
  name: example
spec:
  selectors: {}
  template: ...
```

To match all pods:
```yaml
apiVersion: scheduler.arangodb.com/v1
kind: ArangoProfile
metadata:
  name: example
spec:
  selectors:
    label:
      matchLabels: {}
  template: ...
```

To match specific pods (with label key=value):
```yaml
apiVersion: scheduler.arangodb.com/v1
kind: ArangoProfile
metadata:
  name: example
spec:
  selectors:
    label:
      matchLabels: 
        key: value
  template: ...
```

### Selection

Profiles can be injected using name (not only selectors).

In order to inject specific profiles to the pod use label (split by `,`):

```yaml
metadata:
  annotations:
    profiles.arangodb.com/profiles: "gpu"
```

or

```yaml
metadata:
  annotations:
    profiles.arangodb.com/profiles: "gpu,internal"
```

## Applying profile changes to running pods

Profiles are injected by the admission webhook **only on pod CREATE**. When a pod is injected the webhook
stamps it with:

- `profiles.arangodb.com/applied: "true"`
- `profiles.arangodb.com/profiles: "<applied profile names>"`
- `profiles.arangodb.com/checksum: "<resolved profiles checksum>"`

Because injection happens only on CREATE, changing an `ArangoProfile` that already applies to running pods
has no effect on those pods — they keep the configuration that was injected when they were created. To pick
up the change, the pods must be recreated.

The operator can do this automatically. The `rotate-on-profile-change` feature
(`--deployment.feature.rotate-on-profile-change`, **enabled by default** since 1.5.0) makes the operator scan once per
minute: for every `ArangoDeployment` it checks the profile-injected pods it owns, recomputes the resolved
profiles checksum the same way the webhook does, and when a pod's stamped `profiles.arangodb.com/checksum`
no longer matches, it records a `ProfileChanged` event and **evicts** the pod through the Eviction API. The
eviction respects `PodDisruptionBudget`s, and the pod's owning controller (Deployment, StatefulSet, Job, …)
recreates it — re-admitting it through the webhook with the current profile.

Notes:

- Only pods carrying `profiles.arangodb.com/applied: "true"` and matching a profile are considered; pods
  that were never profile-injected are never touched.
- `ArangoDeployment` members (the `arangod` pods) are **not** rotated by this feature; they are reconciled
  through the normal deployment plan.
- Eviction deletes the pod, so a standalone pod with no controller owner is not recreated. Use the feature
  for pods managed by a controller.
- A pod can opt out of this rotation by carrying a well-known "do not evict" annotation (which a profile
  can stamp through its pod `metadata.annotations`): `cluster-autoscaler.kubernetes.io/safe-to-evict: "false"`,
  or Karpenter's `karpenter.sh/do-not-disrupt: "true"` (or its deprecated `karpenter.sh/do-not-evict: "true"`).
  On a profile change such a pod is left running and a `ProfileChangedSkipped` event is recorded instead of
  evicting it.
