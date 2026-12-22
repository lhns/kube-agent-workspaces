# 0017 One front door and one API

Status: Accepted (2026-12-22). Changes one point of [0007](0007-a-workspace-resource-and-controller.md): the UI plugin no longer writes `Workspace` objects itself.

## Context

This is one platform for its users: chats, workspaces, usage and API keys behind one sign-in. A plugin that writes to Kubernetes would need a credential on the user's home server, and that credential would reach every user's workspaces.

## Decision

The gateway is the only entrance, under one host name: the UI, a small user API, and later the model address for IDEs. It takes the user from Authelia, sets the owner itself and returns only that user's objects. The Paseo plugin has the pages Workspaces, Usage and API keys, and calls this API from the browser on the same origin. There is no second portal.

The user name from Authelia is the one identity: owner of workspaces, and user in LiteLLM.

## Consequences

- The plugin holds no credential and no logic, so Paseo stays replaceable.
- The API needs protection against forged requests, copied from kube-webtop-workspaces.
- Anything that runs in the UI can act as the user. Plugins offered by sandboxes must therefore never run there.
- Administrators and switchboard still use `Workspace` objects directly.
- The gateway holds no LiteLLM admin key; only the controller does.
