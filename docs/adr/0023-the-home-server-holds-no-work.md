# 0023 The home server holds no work

Status: Proposed (2026-12-23), replaced in part by [0033](0033-a-sandbox-holds-any-number-of-projects.md)

## Context

The home server ([0019](0019-a-user-resource-with-a-home-server.md)) is a full Paseo daemon, so Paseo offered it like any machine: projects, agents and terminals could be started where there is no harness and no sign-in. Paseo's own ways to start a project couldn't create a sandbox, and a deleted sandbox left its project behind.

## Decision

Work happens only in sandboxes, **one sandbox per project**.

- Our Paseo build doesn't offer the home server as a place for work and starts a new project on the Sandboxes screen. The home server is the one that served the page and runs our plugin; without the plugin these work as in Paseo's own app.
- In every browser, plugin or not, it also opens no welcome dialog and drops a host that the server it came through no longer lists.
- As a second line of defence the plugin refuses new workspaces, agents and terminals on the home server. It is not a `required` plugin.

This replaces the consequence of 0019 that a user can open a terminal in their home server.

## Consequences

- More patches to carry across Paseo upgrades.
- Paseo has no hook for opening a folder as a project, so that can still be done from outside the app; nothing can be started in it.
- Desktop and phone apps run unpatched and still offer the home server; there only the plugin's refusal holds.
- Nothing is lost: the home server still holds only the chat list and settings.
