# 0022 Call it a sandbox

Status: Proposed (2026-12-23), replaced in part by [0033](0033-a-sandbox-holds-any-number-of-projects.md)

## Context

Paseo, the frontend ([0004](0004-paseo-as-the-first-frontend.md)), calls a folder or repository a *project* and one task in it a *workspace*. Our isolated machine was also a "workspace", and the first user couldn't tell them apart.

## Decision

Everything a user reads calls ours a **sandbox**; "project" and "workspace" stay Paseo's words. The default way of working is one sandbox per project, so a sandbox without a repository opens in a folder of its own name. The `Workspace` resource, API paths, JSON fields, identifiers and the CLI keep their names.

## Consequences

- The button and dialog that create one say "New project", as the user gets a project; it says that the project runs in its own sandbox.
- Code and the Kubernetes resource say `Workspace` where the UI says sandbox.
- Paseo's own dialogs still say "workspace"; where a new project starts there, they lead to the sandboxes ([0023](0023-the-home-server-holds-no-work.md)).
