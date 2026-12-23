# 0004 Paseo as the first frontend

Status: Proposed (2026-12-22)

## Context

Paseo and T3 Code both drive the real Claude Code and Codex. Each user needs one UI for several sandboxes, without a login per sandbox. A Paseo server can hold a list of other hosts, filled from outside, and route the app's traffic to them. T3 Code has no such list for its web app, so it would need a fork.

## Decision

Use Paseo with one small patch (`patches/paseo`). Each user gets one home server without agents, which serves the UI and lists that user's sandboxes. A plugin adds create, pause and delete. T3 Code is tested only if Paseo fails.

The owner prefers Paseo after first use (2026-12-22). The plugin risk below is closed by the patch.

## Consequences

- Plugins offered by a sandbox could run in the UI once approved. The UI should accept plugins from the home server only, which our patch does ([results](../test-results.md)).
- No fork. The home server removes deleted sandboxes with `paseo host rm`.
- Without a password, Paseo treats every direct client as the owner, so network rules are the only protection.
- Paseo's relay is on by default and must be off.
- Desktop and phone apps can't sign in through Authelia; each device would need pairing.
- One maintainer writes nearly all of Paseo.
- Research: [frontends](../research/frontends.md).
