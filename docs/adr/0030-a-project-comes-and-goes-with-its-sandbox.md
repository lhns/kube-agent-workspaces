# 0030 A project comes and goes with its sandbox

Status: Proposed (2026-12-24), replaced in part by [0033](0033-a-sandbox-holds-any-number-of-projects.md)

## Context

With one sandbox per project ([0023](0023-the-home-server-holds-no-work.md)), the first user took a project to be what they create and remove. Creating one happened on a card on the Sandboxes screen, and Paseo's "Remove project" left the sandbox behind.

## Decision

- "New project" is in Paseo's sidebar. Creating closes at once and goes to the project's own page; the sidebar shows the project while its sandbox is set up. Then it opens on Paseo's "New workspace" page, where the first task is typed.
- Removing the last project of a sandbox deletes the sandbox, asked by our dialog. Its disk is kept, as for any deletion.
- A sandbox is never deleted merely because it has no project: a new one has none either.

## Consequences

- Two more patches to carry: `patches/paseo/0009`, as the plugin SDK has no hook for a removal, and
  `0012`, which takes the deleted sandbox's project out of the sidebar before the server it is
  reached through stops listing it.
- Removing a project of a sandbox that isn't connected, or of a repository open in two sandboxes, stays Paseo's own and leaves the sandbox.
- The SDK adds a project only by opening a workspace in it, so a new project has one empty workspace beside the one its first task makes.
- Paseo's plugin SDK can't list or restore an archived workspace, so Open on a card may make a second one.
