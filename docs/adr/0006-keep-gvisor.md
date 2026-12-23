# 0006 Keep gVisor

Status: Proposed (2026-12-22)

## Context

No worker has `/dev/kvm`, so microVMs are not available. Codex's own sandbox used to fail in gVisor, and the cluster's release contains the fix. OpenShell would bring secret injection and a spawn API, but needs Landlock, which gVisor has only behind a test-only flag.

## Decision

Workspaces run under the existing `RuntimeClass gvisor`, with Codex's own sandbox switched on.

## Consequences

- Pods must not set the `RuntimeDefault` seccomp profile, because it blocks the user namespaces Codex needs. gVisor stays the boundary to the node.
- Codex commands started in parallel fail in about 8 to 14% of cases until gVisor PR 17815 is in the build ([results](../test-results.md)). The cluster now runs a build with the fix.
- OpenShell is worth another look once gVisor's Landlock support is official. Research: [gVisor and Codex](../research/gvisor-and-codex.md).
