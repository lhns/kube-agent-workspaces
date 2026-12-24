# 0028 Sign-ins are a plugin of their own

Status: Proposed (2026-12-24)

## Context

Signing in to a model provider belongs at the model selector, where the need shows, not on a sandbox's card.

## Decision

The home server's bundled plugin offers it in the composer of a sandbox reached through that server. It becomes a plugin of its own together with accounts per user.

## Consequences

- Patch 0005 lets a sandbox's composer show the home server's bundled plugin's items, with the sandbox as the host, and gives sign-in terminals no tab. A sandbox's own plugins still never run, and no other plugin of the home server shows there.
- Nothing says whether a sandbox is signed in without running a command, so the button is always there and claims no state.
- GitHub isn't a model provider and stays on the card.
