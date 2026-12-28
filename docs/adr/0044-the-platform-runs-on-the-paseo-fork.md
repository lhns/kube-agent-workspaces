# 0044 The platform runs on the Paseo fork

Status: Proposed

Carries out [0042](0042-general-changes-live-in-a-paseo-fork.md).

## Context

The fork has its first version and Paseo 0.22.4. It also manages accounts itself, in the config of a host: a page in the settings, sign-ins, "Add account", a notice in the chat. On the platform accounts belong to the user and reach all sandboxes ([0031](0031-accounts-belong-to-users-litellm-uses-them.md)).

## Decision

- The home server's image is the fork at a pinned commit, plus `patches/paseo`, plus our plugin. A patch the fork has is gone here; one it has in part keeps only what needs sandboxes or our plugin.
- For the home server and its sandboxes one question in the app, "does this host keep its accounts?", is answered with no (patch 0034). All the fork's account controls ask it, so ours never stand beside them.
- Our entries keep their ids and labels. The app reads the agent of `kaw-<agent>-…` from the id, since a sandbox's Paseo may not tell what an entry extends.
- Sandboxes keep Paseo's own published image. The fork's server would add only that field, and accounts kept in a sandbox, which we don't want.

## Consequences

- A new Paseo release is taken in the fork, then its commit is pinned in `.github/workflows/paseo.yaml`. The commit has to stay reachable in the fork.
- The app and the sandboxes can be on different Paseo versions. The browser tests run the new app against the sandboxes' version.
- Our row of accounts in the model picker stays a patch until the fork's picker takes its accounts from outside.
