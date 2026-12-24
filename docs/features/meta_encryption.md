---
layout: page
title: Meta Encryption
parent: List of all features
nav_order: 70
grand_parent: Resources
---

# Meta Encryption

## Feature Description

When enabled (`--deployment.feature.meta-encryption`), the integration sidecars wrap every object that is stored in Meta V1 with a secret in a second layer of encryption, AES-256-GCM with a key per deployment. Callers and the API stay the same. When the feature is disabled again, the Operator writes the old format back.

The flag applies to all ArangoDeployments. Every pod with a sidecar that serves Meta V1 has to restart once, and no object is wrapped before that. The Operator restarts the ArangoDB pods that run the central sidecar, a single server is not available during that time. All other pods are listed in the condition `MetaEncrypted`, restart them by hand or use [Rotate On Profile Change](rotate_on_profile_change.md).

**Why:** Security standards ask for encryption at rest with keys that are managed and rotated.

**Benefits:**
- Every deployment has its own key, created by the Operator.
- The Operator rotates the key once a year, without downtime and without a restart of any pod.
- Existing objects are migrated in the background.

| Property | Value |
|:--- |:--- |
| Operator version | `1.5.0`+ |
| ArangoDB version | >= 3.8.0 |
| Kubernetes | Any |
| Edition | Community, Enterprise |
| State | Alpha |
| Enabled by default | No |
| Feature flag | `--deployment.feature.meta-encryption` |

## Keys

The keys are in the Secret `<deployment>-meta-encryption`. Every entry is a key of 32 bytes, and the entry `active`, which the Operator maintains, names the key for new objects. Every object stores the name of its key, so several keys can be in use at the same time.

The Operator creates the Secret and never deletes it or any key in it, also not when the ArangoDeployment is deleted. Without their key the objects cannot be read, also not from a backup of the database. Save a copy of the Secret when it is created and after every rotation, and keep it in a different place than the backups. Before you restore a backup into another ArangoDeployment, add the old keys without the entry `active` to its Secret. If the feature is off there, create the Secret with the old keys, and the Operator writes the old format back after the restore.

Do not delete the Secret before the condition is `Disabled`, and never change the value of a key, add a new key instead. A tool that manages the Secret has to keep the entry `active` and all keys.

## Key Rotation

The Operator adds a new key when the newest one is a year old. To rotate earlier, add a key with a name that comes last in ASCII order, a key with any other name is only used to read objects. The names that the Operator gives start with the creation time:

```bash
kubectl patch secret <deployment>-meta-encryption --type merge -p "{\"data\":{\"$(date -u +%Y%m%dT%H%M%SZ)-$(openssl rand -hex 8)\":\"$(openssl rand -base64 32)\"}}"
```

The Operator makes the key active after 3 minutes, because the kubelet needs up to 90 seconds with default settings to bring it to every sidecar. After another 3 minutes no sidecar uses the previous key for new objects, and the Operator moves all objects to the new key, which gives each of them a new revision.

The rotation is done when the condition is `Wrapped` and its `hash` is the name of the new key. From then on no object in the database needs the previous keys, but older backups do.

The Operator does not replace a key by age if you gave it a name in another format, or if the Secret has an owner.

## Status

The condition `MetaEncrypted` of the ArangoDeployment shows the state:

| Status | Reason | Meaning |
|:--- |:--- |:--- |
| True | Wrapped | Every object is wrapped with the newest key. If the message names pods, restart them, their sidecar cannot read the objects |
| True | Rotating | The sidecars are changing over to a newer key |
| False | Waiting For Pods | The sidecar of the listed pods cannot read wrapped objects, restart the pods. With another image in `spec.integration.sidecar.image` this does not end |
| False | Waiting For Profiles | New pods do not get the key yet. If this stays, check that the Operator runs with `--operator.scheduler` and that `spec.integration.sidecar.image` does not name another image |
| False | Enabling | The sidecars are changing over to the new format |
| False | Objects Left | Some objects cannot be moved to the newest key. If their key is not in the Secret, add it. The log of the Operator has the errors |
| False | Key Missing | The Secret is gone while objects need it, restore it as described below |
| False | Key Invalid | The newest key does not have 32 bytes, or the Secret has no key |
| False | Disabling, Disabled | The old format is being written back, or is back everywhere |

If the Secret is gone, the running pods still have the keys. Do not restart them before the Secret is back. First compare your copy with the folder `/secrets/meta-encryption` in the sidecar of a running pod and add the keys that your copy does not have, because the restored Secret replaces the keys in the pods. New ArangoDB pods start without the keys, other new pods with a sidecar that serves Meta V1 wait for the Secret.

If the message under `Enabling`, `Rotating` or `Disabling` does not change for more than 10 minutes, check the log of the Operator.

Before a downgrade to an Operator without this feature, disable it and wait for `Disabled` in every ArangoDeployment. Backups that were made while it was enabled can only be used with an Operator that has the feature.
