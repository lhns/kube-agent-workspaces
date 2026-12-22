# 0016 Shape of the `Workspace` resource

Status: Proposed (2026-12-22), being built

## Context

[0007](0007-a-workspace-resource-and-controller.md) and [0014](0014-one-identity-and-proxy-per-sandbox.md) say what a workspace is. The controller, the CLI, the Paseo plugin and switchboard all need the same fields, which are hard to change later. The [tests](../test-results.md) settled how one sandbox uses two proxies.

## Decision

`Workspace`, `workspaces.lhns.github.io/v1alpha1`, namespaced, short name `ws`.

| Field | Meaning |
| --- | --- |
| `spec.owner` | user name, immutable |
| `spec.profile` | name of an entry in the controller's configuration: image, resources, runtime class, storage class. Default `default` |
| `spec.repository.url`, `.ref` | optional, cloned once into `/workspace`, immutable |
| `spec.storage` | volume size, can only grow |
| `spec.grants` | names of entries in the controller's configuration, never secrets or host names |
| `spec.powerState` | `On` (default) or `Off` |
| `status` | `phase` (`Off`, `Starting`, `Running`, `Stopping`, `Error`), `message`, `url`, `serverID`, `podName`, `observedGeneration`, `conditions` |

A **grant** in the configuration has a name, the hosts it opens, and optionally a secret with the header and the environment variable it is used in. The sandbox gets the placeholder in that variable; only the proxy gets the secret.

For a workspace `x` the controller creates:

- `Sandbox` `x`, and `PersistentVolumeClaim` `x-home` **without** an owner reference, so it survives. A volume that belongs to another workspace, also a deleted one, is refused with phase `Error`.
- A proxy `x-proxy`: ServiceAccount, Deployment, Service, ConfigMap, `VirtualNetwork`, and its own CA. The CA's key is mounted only in the proxy.
- The proxy pod runs iron-proxy twice: one opens TLS and holds the secrets, the other checks host names only and is for Claude and ChatGPT. The sandbox's `HTTPS_PROXY` leads to the first. For the second, `hostAliases` point the vendor names at the proxy Service.

Everything but the volume has an owner reference to the `Workspace`, so Kubernetes removes it and no finalizer is needed.

## Consequences

- Whoever can write a `Workspace` directly can set any owner. Until the gateway exists, only administrators may.
- The grants an owner may use are checked by the gateway later. The controller only checks that they exist.
- The network rules that hold for all sandboxes and proxies are in the Helm chart and select labels the controller sets.
- A changed grant restarts the proxy, not the sandbox, unless it adds a variable.
- Vendor addresses in `hostAliases` are fixed at pod start; the Service keeps its address as long as the workspace exists.
