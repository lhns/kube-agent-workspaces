# 0030 A project comes and goes with its sandbox

Status: Proposed (2026-12-24)

## Context

With one sandbox per project ([0023](0023-the-home-server-holds-no-work.md)), the first user took a project to be what they create and remove. Creating one happened on a card on the Sandboxes screen, and Paseo's "Remove project" left the sandbox behind.

## Decision

- "New project" is in Paseo's sidebar. Creating closes at once and goes to the project's own page; the sidebar shows the project while its sandbox is set up.
- Removing the last project of a sandbox deletes the sandbox, asked by our dialog. Its disk is kept, as for any deletion.
- A sandbox is never deleted merely because it has no project: a new one has none either.

## Consequences

- One more patch to carry (`patches/paseo/0009`): the plugin SDK has no hook for a removal.
- Removing a project of a sandbox that isn't connected, or of a repository open in two sandboxes, stays Paseo's own and leaves the sandbox.
- What opens a new project runs in the plugin, on no screen. It can only take the user to it while one of the plugin's screens has lent it Paseo's navigation.
