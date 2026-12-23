---
layout: page
parent: Custom resources overview
title: Scheduler resources
grand_parent: Resources
---

# Scheduler Custom Resources

The `scheduler.arangodb.com` API group has four resources that create a Kubernetes workload with the
[ArangoProfile](arango-profile-resource.md) templates applied to it:

| Kind | Creates | Spec |
|:--- |:--- |:--- |
| `ArangoSchedulerPod` | Pod | `profiles` + the Kubernetes `PodSpec` fields |
| `ArangoSchedulerDeployment` | Deployment | `profiles` + the Kubernetes `DeploymentSpec` fields |
| `ArangoSchedulerBatchJob` | Job | `profiles` + the Kubernetes `JobSpec` fields |
| `ArangoSchedulerCronJob` | CronJob | `profiles` + the Kubernetes `CronJobSpec` fields |

The resources are reconciled by the Scheduler operator (`--operator.scheduler`, Helm value
`operator.features.scheduler`). They are usually created through the Scheduler V1 integration rather than by hand.

## Spec

The spec of each resource is the spec of the Kubernetes workload it creates (the fields are inlined), plus:

- `profiles`: names of the ArangoProfiles to apply in addition to the profiles selected by the labels of the resource.

The profiles are resolved the same way as for profile injection into Pods: the profiles whose
`spec.selectors` match the labels of the resource, plus the profiles named in `spec.profiles`, ordered by
priority. Every resolved profile must be ready. The rendered templates are applied to the workload template,
and the workload is created with the resource as its owner, with the name, labels and annotations of the resource.

```yaml
apiVersion: scheduler.arangodb.com/v1beta1
kind: ArangoSchedulerBatchJob
metadata:
  name: example
  labels:
    profiles.arangodb.com/deployment: my-deployment
spec:
  profiles:
    - gpu
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: job
          image: busybox
          command: ["echo", "done"]
```

## Status

The status keeps:

- `object`: the reference to the created workload, with a checksum of the profiles and the spec it was created from.
- `profiles`: the names of the profiles applied to the workload.
- the status of the created workload (inlined), e.g. the Pod phase or the Job completions.
