# 0026. Sandbox names belong to their user

Status: Proposed

## Context

All sandboxes live in one namespace, and a `Workspace`'s name, from which its volume, Service and secrets follow, was what the user typed. So a name could be used once: the second user was told it is taken, and learned that it exists; a kept disk blocked it for everybody. Names default to the repository's, so two users of one repository collided.

## Decision

The object's name is `<name>-<h>`, with `<h>` the first six hex digits of the hash that names the owner's `User`. The user and the API see `<name>`: it is derived by removing the owner's suffix, so the resource has no new field. The gateway looks a name up among the caller's own objects, `<name>-<h>` first and then an object called `<name>` from before. `kubectl` and `kaw` use object names.

## Consequences

- One namespace, and nothing to migrate. Old sandboxes and disks keep their object names, also when restored.
- A new name has at most 25 characters instead of 32, fewer in a namespace of more than 20.
- Objects, pods and volumes show the suffix, among them in status messages meant for administrators.
- Two users whose names share the six digits also share their sandbox names: the second to use one is told it is taken. Nothing else follows, as the owner is checked on every request.
- `kaw` can make `<name>` and `<name>-<h>` for one user. Both are then called `<name>`, and the API serves only the second.
