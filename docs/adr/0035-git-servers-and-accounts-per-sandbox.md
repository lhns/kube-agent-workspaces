# 0035 Git servers and accounts are chosen per sandbox

Status: Proposed (2026-12-25)

Supersedes [0024](0024-github-sign-in-in-the-sandbox.md). Extends [0031](0031-accounts-belong-to-users-litellm-uses-them.md) and [0032](0032-a-sign-in-service-makes-account-tokens.md).

## Context

Users want to work with any Git address, but sandboxes reach only listed hosts. They sign in to GitHub in every sandbox, and its agents can read the token. Without a sandbox there is no search for repositories.

## Decision

- A user opens any public Git server for one sandbox by typing its address: port 443, and only git's paths for reading. Only the user API does it, so an agent can't.
- Private networks stay closed. The proxy and the controller check each address they connect to. The administrator lists exceptions (`accounts.gitServers`).
- A Git account is an `Account` with a kind and a server's address. LiteLLM doesn't get it.
- A sandbox uses the accounts chosen for it, at most one per server, none by default. Its proxy replaces constant stand-ins with the token of the server asked, on the paths of git and the API only.
- There is no choice per project in a sandbox: its projects share the proxy, so it would be no limit.
- GitHub accounts come from the unchanged `gh auth login` in the sign-in service, others from a pasted token. With `--no-expiring` GitHub gives a token that lasts (tried with a real account), so nothing renews it; should GitHub stop doing so, renewing has to be built.
- The controller checks tokens and searches repositories. The gateway still reads no Secret.

A list of servers by the administrator was the alternative for public ones; it would protect against an agent sending data to a server the user trusts, at the price of asking the administrator for each. A GitHub App of the administrator's own can be added later.

## Consequences

- An agent can send data to every server the user opened for its sandbox.
- No agent can read or keep a token. Agents in a chosen sandbox can use all it covers, and leave access behind on the server, such as a deploy key.
- git LFS doesn't work on private repositories: servers repeat the login in its answers, which would hand the token to the sandbox.
- Two accounts on one server take two sandboxes.
- A new server or account replaces the sandbox's proxy and cuts its open connections; the sandbox keeps running.
- The controller, which can read every Secret, now talks to servers that users type.
- A GitHub sign-in stays valid until it is removed at GitHub, also after the account is deleted here.
- Existing sandboxes lose their login at the next start and have no account until one is chosen.

