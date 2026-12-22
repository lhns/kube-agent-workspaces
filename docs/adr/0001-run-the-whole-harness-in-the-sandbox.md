# 0001 Run the whole harness in the sandbox

Status: Proposed (2026-12-22)

## Context

A harness can run inside the sandbox, or stay outside and send only its file edits and commands there. Codex has experimental support for the second way, Claude Code has none, and ACP v2 removes the methods that could have helped.

## Decision

The harness runs whole inside the sandbox. The spawn API still records where the harness runs and where the workspace is as two separate fields.

## Consequences

- Every harness behaves the same, and native tools, hooks and local MCP servers keep working.
- The pod holds the harness's login (see [0009](0009-subscription-logins-stay-in-the-pod.md)).
- Remote access can be added later for pods that must not hold a login. Research: [remote filesystem and shell](../research/remote-hands.md).
