# 0034 The home server adds projects

Status: Proposed (2026-12-25)

## Context

With [0033](0033-a-sandbox-holds-any-number-of-projects.md) a project is added to a sandbox that may still have to be created or started. That can take minutes, during which the browser may be reloaded or closed. Paseo's "Add project" sheet keeps what it does in the open sheet and offers only machines that are on.

## Decision

- The server half of our plugin waits for the sandbox and then adds the project with Paseo's own requests: create the folder, or clone, then switch the branch and set the name. Patch 0014 lets a plugin make them.
- It keeps `kaw-projects.json` on the home server's volume: the projects being set up, and what each sandbox held when last looked at.
- Repositories are cloned into the running sandbox for every new project. The clone at the sandbox's start stays for sandboxes that have it and for users of the API.

## Consequences

- The home server holds a list of project names and repository addresses, but still no work ([0023](0023-the-home-server-holds-no-work.md)). Losing the file only loses what was being set up.
- After a restart of the home server nothing goes on until a browser is open: the plugin gets its connection from a call.
- Paseo stops a clone after 5 minutes, and a host the sandbox may not reach is refused only once it runs.
