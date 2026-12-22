# 0005 ACP as the exit door

Status: Proposed (2026-12-22)

## Context

ACP is the best open standard between a frontend and a harness. Paseo and T3 Code still use the native interfaces for Claude and Codex, because ACP carries fewer features. Its network transport is a draft.

## Decision

The setup doesn't depend on ACP. The image will include the ACP adapters for Claude Code and Codex, so any ACP client can be attached.

## Consequences

- No feature is lost today for the sake of the standard.
- The adapters need version updates although they are rarely used.
- The long-term goal is a common layer: every harness reached over ACP, and frontends that can be swapped. It is worth building when all of this holds:
  - ACP v2 and its network transport are stable, and a dropped connection loses no messages;
  - permission prompts, questions, subagents and resuming work over ACP for Claude Code, Codex and the open-model harness as they do natively;
  - subscriptions may be used that way under the vendors' terms;
  - at least one frontend we would use speaks ACP to remote harnesses.
- callguard stays in the harness hooks either way: over ACP it would only see the calls a harness asks about ([0008](0008-callguard-in-the-harness-hooks.md)).
