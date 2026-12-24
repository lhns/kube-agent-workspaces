# 0020 The gateway only asks for a kept disk to be deleted

Status: Proposed (2026-12-23)

## Context

A deleted workspace keeps its volume and blocks its name. Its user should be able to delete it. The gateway is what users talk to, so it is the part most likely to be taken over. Kubernetes can't limit access to volumes by label: a gateway that may delete one may delete all in the namespace, LiteLLM's database included.

A deleted workspace's files should also be usable again: its user should get them back, not only delete them.

## Decision

The gateway gets no rights on volumes.

- The controller marks each workspace's volume with its owner's `User` name, and lists in `User.status.disks` those whose workspace is gone.
- For the signed-in user, the gateway creates a `DiskDeletion` (user, workspace, volume UID, the UID taken from that list). Creating them is its only new right.
- The controller checks the request against the live objects: the volume's UID, owner and workspace labels, that its workspace is gone and no pod mounts it. Only then does it delete the volume.

Restoring works the same way round: the gateway only writes a `Workspace`.

- `Workspace.spec.restoreVolumeUID`, immutable, names the kept volume of the same name. The gateway takes the UID, the repository and the size from `User.status.disks`.
- The controller takes the volume over only if the UID matches, it is a disk of the owner, it isn't being deleted and no running pod mounts it. It does so by changing the workspace-UID label with a patch bound to UID and resourceVersion, as the deletion is, so of a deletion and a restore only one happens.
- Without the field a kept volume is never taken over, and with it no new volume is ever made.
- The volume keeps the repository in annotations; workspaces deleted before that restore without one.

## Consequences

- A taken-over gateway can restore nothing it couldn't already reach: it writes workspaces for any user anyway.
- A taken-over gateway can still ask for the deletion of any kept, labelled disk. It can't delete a disk in use, a home server's, LiteLLM's, or one from before the label whose workspace was already gone.
- The controller may now list and delete volumes.
- Volumes that no workspace ever labelled stay with the administrators.
- A request outlives the gateway and is retried until it is done or refused. A refusal is in the controller's log.
