# 0005 ACP as the exit door

Status: Proposed (2026-12-22)

## Context

ACP is the best open standard between a frontend and a harness. Paseo and T3 Code still use the native interfaces for Claude and Codex, because ACP carries fewer features. Its network transport is a draft.

## Decision

The setup doesn't depend on ACP. The image includes the ACP adapters for Claude Code and Codex, so any ACP client can be attached.

## Consequences

- No feature is lost today for the sake of the standard.
- The adapters need version updates although they are rarely used.
- Look at this again when ACP v2 and its network transport are stable.
