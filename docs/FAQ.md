---
title: "Local-path-provisioner module: FAQ"
description: "Answers to common questions about the local-path-provisioner module of Deckhouse Platform: Prometheus on local disks, changing the volume path, taking a node with volumes out of the cluster, the Pod `fsGroup` on a volume and the update to Deckhouse Platform 1.79."
weight: 55
---

## How to store Prometheus data on local disks?

To keep the Prometheus data on the local disks of the nodes where Prometheus runs, do the following:

1. Create a LocalPathProvisioner.
   In `nodeGroups`, list the node group where the Prometheus Pods run; in `path`, set the directory on the nodes for the data:

   ```yaml
   apiVersion: deckhouse.io/v1alpha1
   kind: LocalPathProvisioner
   metadata:
     name: localpath-system
   spec:
     nodeGroups:
     - system
     path: "/opt/local-path-provisioner"
   ```

1. In the settings of the `prometheus` module, set [`storageClass`](/modules/prometheus/configuration.html#parameters-storageclass)
   and [`longtermStorageClass`](/modules/prometheus/configuration.html#parameters-longtermstorageclass) to the name of the new StorageClass:

   ```yaml
   storageClass: localpath-system
   longtermStorageClass: localpath-system
   ```

1. Wait until the Prometheus Pods restart.

## What happens to existing volumes when the volume path changes?

New volumes are created in the new `path`, and volumes created earlier stay in the old directory.

With `reclaimPolicy: Delete`, a helper Pod removes the directory of a deleted volume and mounts the old path to do so.
When Pod Security Standards in system namespaces reject Pods instead of only warning about them,
the SecurityPolicyException `helper-<NAME>` allows only the current path, where `<NAME>` is the name of the LocalPathProvisioner.
The helper Pod for an old volume is then rejected: the PersistentVolume stays `Released`, and its data stays on the node.
With `reclaimPolicy: Retain`, the default, no helper Pod is started on deletion, and this limitation does not apply.

Before changing `path`, delete the PersistentVolumeClaims of the volumes created in the old path.
If such a volume stays `Released` after the change, delete its directory on the node and then the PersistentVolume.

## How do I take a node with volumes out of the cluster?

A volume of the module is a directory on the node where it was created, and a Pod that uses it runs only on that node. The module does not move volumes to other nodes, so a volume is available only while its node is in the cluster. The data of the volume is lost when the server of the node is reinstalled, when its disks are wiped or reused, and when the virtual machine of the node is deleted with its disks.

Draining and rebooting a node keep the data. After a drain, a Pod with a volume on the node stays `Pending` until the node is uncordoned.

To take a node with volumes out of the cluster, do the following:

1. List the PersistentVolumes of the module on the node and the PersistentVolumeClaims bound to them:

   ```shell
   d8 k get pv -o json | jq -r --arg node <node-name> '.items[] | select(.metadata.annotations["local.path.provisioner/selected-node"] == $node) | [.metadata.name, .spec.storageClassName, (.spec.claimRef.namespace // "") + "/" + (.spec.claimRef.name // ""), .status.phase] | @tsv'
   ```

1. Copy the data of the volumes you need off the node: with the tools of the application, such as database replication, or by restoring it from a backup on another node.
   To copy a volume as files, stop the application that writes to it first. The data of the volume is in the `<PV_NAME>_<NAMESPACE>_<PVC_NAME>` directory in `path` of the LocalPathProvisioner on the node.
1. Delete the PersistentVolumeClaims of the volumes on the node while the node is still in the cluster.
   With `reclaimPolicy: Delete`, the module removes the directory and the PersistentVolume.
   With `reclaimPolicy: Retain`, the default, the PersistentVolume and the directory stay: delete the PersistentVolume, and delete the directory if the server stays in use.
1. Take the node out of the cluster as described in [How do I take a node with volume data out of the cluster?](/modules/node-manager/faq.html#how-do-i-take-a-node-with-volume-data-out-of-the-cluster) in the `node-manager` documentation.

## How do I apply the Pod `fsGroup` to a volume?

By default, the module creates PersistentVolumes of the `hostPath` type. kubelet does not apply the `fsGroup` of the Pod `securityContext` to volumes of this type: the volume directory stays owned by `root:root` with the `0777` mode. An application that needs its data directory to belong to the `fsGroup` group may fail to start on such a volume.

To make kubelet apply `fsGroup`, create a volume of the `local` type: add the `volumeType: local` annotation to the PersistentVolumeClaim. When it mounts such a volume, kubelet assigns the `fsGroup` group to its directory and files and sets the setgid bit on directories, so new files get the same group.

An example of `volumeClaimTemplates` for a StatefulSet:

```yaml
volumeClaimTemplates:
- metadata:
    name: data
    annotations:
      volumeType: local
  spec:
    accessModes:
    - ReadWriteOnce
    storageClassName: localpath-system
    resources:
      requests:
        storage: 10Gi
```

Keep the following in mind:

- The annotation takes effect only when the volume is created; the type of an existing PersistentVolume does not change. To move a volume to the `local` type, copy its data to a new PersistentVolumeClaim with the annotation.
- By default, kubelet changes the group of all volume files on every mount. For a volume with many files, set `fsGroupChangePolicy: OnRootMismatch` in the Pod `securityContext`: the group is then changed only if it does not match on the root directory of the volume.

## What happens to the module on the update to Deckhouse Platform 1.79?

Before Deckhouse Platform 1.79, the module was part of Deckhouse Platform.
On the update to 1.79, a cluster that runs the embedded module switches to this module automatically:
the module is downloaded from the `deckhouse` ModuleSource, and the update waits until the module is available there.

The LocalPathProvisioners, the StorageClasses and the PersistentVolumes are kept.
The module Pods restart once, because the image and the image pull Secret change.
Until the new Pods are `Ready`, volumes are not created or removed.
