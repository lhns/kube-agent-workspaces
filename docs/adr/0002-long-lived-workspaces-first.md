# 0002 Long-lived workspaces first

Status: Proposed (2026-12-22)

## Context

Codex needs its own login per sandbox, and sessions are stored on the sandbox's disk. Both are awkward for a throwaway pod per task.

## Decision

Version 1 has a few named workspaces, each a `Sandbox` with its own volume. Pods per task are left to switchboard.

## Consequences

- Workspaces need a namespace of their own, because `sandboxes` in k0s-flux is for pods without volumes (its ADR 0082).
- The number of workspaces is limited by the workers' memory.
- pv-reaper keeps the volume of a deleted PVC, so deleting a volume must be an explicit step.
