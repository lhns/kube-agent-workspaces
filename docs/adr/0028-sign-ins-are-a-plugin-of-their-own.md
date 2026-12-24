# 0028 Sign-ins are a plugin of their own

Status: Proposed (2026-12-24)

## Context

Signing in to a model provider belongs at the model selector, where the need shows, not on a sandbox's card. It is also useful on any Paseo host, without our gateway or controller.

## Decision

A second bundled plugin, `sign-in`: one package with a half in the app and a half that runs in the sandbox. The home server's image brings it, and Paseo trusts it like our other plugin. In the composer of a sandbox reached through that server, Paseo shows its item with the sandbox as the host.

The two plugins share no code. A host can replace how an account signs in with a command `paseo-sign-in-<account>` on its PATH. The sandbox plugin opens the sign-in through a page event, which is their only tie.

## Consequences

- One more bundled id in the Paseo patch, which also lets a sandbox's composer show the home server's bundled items. A sandbox's own plugins still never run.
- Terminals named `paseo-sign-in-*` get no tab of their own, whoever opens them.
- Without the sandbox plugin on the home server, sandboxes get no item.
- Small UI helpers are copied into both plugins.
