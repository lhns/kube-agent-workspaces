# 0024 GitHub sign-in in the sandbox

Status: Superseded by [0035](0035-git-servers-and-accounts-per-sandbox.md) (2026-12-23)

## Context

A private repository can't be cloned before its user has signed in, and agents need to push. The sandbox is where sign-ins already happen ([0009](0009-subscription-logins-stay-in-the-pod.md)).

## Decision

The workspace image has the GitHub CLI. `kaw-github-login` signs in with GitHub's device flow, and git uses that login for `https://github.com`. Where git has no name or email, commits get the account's name and noreply address. The token stays in the sandbox's home volume. The clone at the start never asks and never blocks: a repository that can't be cloned is skipped, leaving its folder empty, and the script clones into that folder after signing in. So the sandbox has one folder, and Paseo one project, before and after. A folder with other files is left alone.

## Consequences

- An agent in the sandbox can read the token and use every repository the login covers, on any sandbox host that reaches GitHub. It lasts until revoked on GitHub, and stays on a kept disk.
- For less, leave the sign-in out and use a grant with a fine-grained token in the proxy ([0010](0010-iron-proxy-for-other-secrets.md)): the sandbox sees a placeholder.
- Such a grant must not use `GH_TOKEN` or `GITHUB_TOKEN` if users should also sign in: gh then refuses.
- The login doesn't ask for the `workflow` scope, so pushes that change GitHub Actions workflows are refused. `gh auth refresh -s workflow` adds it.
- Only github.com: other hosts need a grant.
