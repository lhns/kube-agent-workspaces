# 0009 Subscription logins stay in the pod

Status: Proposed (2026-12-22)

## Context

Anthropic explicitly allows signing in to the unmodified Claude Code with your own plan, and bars developers from handling those credentials for users. A personal injecting proxy isn't addressed. Codex logins must not be shared between machines.

## Decision

You sign in to Claude Code and Codex inside each workspace. Every workspace has its own Codex login.

## Consequences

- An agent in the pod can read these logins.
- Different sandboxes can use different accounts.
- Egress limits reduce that risk but don't remove it.
- Pods for untrusted code need another approach, for example [0001](0001-run-the-whole-harness-in-the-sandbox.md)'s remote access.
