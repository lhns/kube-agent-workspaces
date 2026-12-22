# 0007 A `Workspace` resource and its controller

Status: Proposed (2026-12-22)

## Context

A library working directly on `Sandbox` objects was the first idea. With several users, whoever can write a `Sandbox` can start any pod in the namespace and pick any identity. A sandbox also comes with an identity, a proxy and network rules that must be created and removed together.

## Decision

A small `Workspace` resource holds owner, profile, grants and power state. A controller turns it into a `Sandbox` and everything around it. The UI plugin, the CLI and switchboard write only `Workspace` objects.

## Consequences

- There is a service to run and an API to keep stable.
- This is a new project. It copies parts of kube-webtop-workspaces (login headers, CSRF protection, start page, token check), whose own model is one desktop per user.
- The owner must be set by the server from the caller's login, never taken from the request.
- Volumes are kept and names never reused.
