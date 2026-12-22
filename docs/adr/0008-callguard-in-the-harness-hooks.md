# 0008 callguard in the harness hooks

Status: Proposed (2026-12-22)

## Context

callguard could sit in an ACP proxy, but a proxy decides only the calls a harness asks about. Codex has no mode that asks about every call, and the chosen frontends don't use ACP for Claude and Codex.

## Decision

callguard runs in each harness's pre-tool hook. Codex gets a new adapter in which `ask` becomes `deny`, with `onFailure: block`. Policy and hook configuration are root-owned in the image.

## Consequences

- On Codex, a person can't approve a call that callguard wants to ask about.
- The hook is not the security boundary; the pod is.
- An ACP mode stays possible as an extra. Research: [ACP and harnesses](../research/acp-and-harnesses.md#4-where-callguard-fits).
