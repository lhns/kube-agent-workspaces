# Apache Maka

Looked at on 22 December 2026: [apache/maka](https://github.com/apache/maka), Apache-2.0, in the Apache incubator, first commit in May 2026, about 6,100 stars, release 0.3.0 on 13 December plus nightly builds. Read from its documents and parts of the source on `main`; nothing was installed.

## What it is

One background service in Rust (the Host) with its own agent, and clients for desktop, terminal, iPhone and the web. A Maka Server lists several hosts ("Fleet") and relays to them. It is the closest competitor to Paseo that we have seen.

## Compared with what we need

| Need | Maka |
| --- | --- |
| Claude and ChatGPT subscriptions through the vendors' own tools | yes: Claude Code in a terminal it controls, Codex through `app-server` |
| Permission prompts of these tools in the UI | **no**: it starts Claude Code with `--dangerously-skip-permissions` and Codex with `approvalPolicy: never` and `danger-full-access` |
| OpenCode or omp | not built in; possible through ACP |
| Web interface with several sandboxes | yes, with host directory and relay |
| Users from Authelia or LDAP | not found; access is by admin token, invitation and device pairing |
| Kubernetes, one sandbox per workspace, secrets outside the sandbox | not found |

## Decision

Stay with Paseo. Without the vendors' prompts we would lose what the user sees and approves today, and the parts we build ourselves (controller, proxy, sign-in) would still be needed.

## Worth taking over as ideas

- **One "Waiting on you" list** of open approvals and questions across all workspaces. Fits our Paseo plugin.
- **Never repeat an action whose outcome is unknown.** After a crash it is marked `Unknown` instead of run again. Relevant for switchboard.
- **Usage of the subscriptions next to the costs.** Its code reads plan limits, for Codex among others. Fits the usage page.

## Look again when

it can pass on the vendors' permission prompts, or gets sign-in for several users. It has a headless Linux build, so it could then be tried in one of our sandboxes without changing the controller.
