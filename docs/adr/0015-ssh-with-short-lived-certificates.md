# 0015 SSH with short-lived certificates

Status: Proposed (2026-12-22)

## Context

Sandboxes should also log in to other systems by SSH. iron-proxy has an SSH listener, but it's labelled for local development, runs only commands and file transfers, and needs an authorizer of our own.

## Decision

OpenBao signs SSH certificates valid for about ten minutes, against the sandbox's identity. Hosts trust its CA and accept an unprivileged `agent-<owner>` account. The certificate names owner and sandbox.

## Consequences

- OpenBao is a new and sensitive service, added only when SSH is needed.
- Each host needs its SSH server configured once per owner, not per sandbox.
- A stolen certificate works until it expires. Open sessions must be ended separately.
- SSH can't pass through iron-proxy's normal tunnel, so granted hosts need their own network rule.
