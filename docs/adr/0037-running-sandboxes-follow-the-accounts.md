# 0037 Running sandboxes follow the accounts

Status: Proposed (2026-12-26)

Extends [0031](0031-accounts-belong-to-users-litellm-uses-them.md).

## Context

The list of accounts was a variable of the sandbox, and each account an entry of its proxy. A new account needed a restart of the sandbox and replaced the proxy, which cut running answers.

## Decision

- The pod shows the list as a file, `/etc/kaw/accounts/accounts.json`: id, label, harnesses, models with their thinking levels, and the stand-in. It is an annotation of the pod, which agent-sandbox copies to the running one. The list names no frontend; Paseo's entries are one thing made of it.
- The image follows the file with the same script that runs at the start, then has Paseo reread its configuration and the models of OpenCode and omp.
- A sandbox's keys of all accounts start with one value, followed by the account's id. Its proxy replaces only that value's stand-in, so it doesn't know the accounts and never changes with them.
- The image says itself whether it follows the list. For one that doesn't, the note about a restart stays.

A mounted ConfigMap took a minute to arrive. The home server writing the entries was the other way: it can't write the files that Codex and OpenCode need, and every sandbox would depend on it.

## Consequences

- An account counts in running sandboxes within seconds, and running answers go on, also those of a removed account.
- The first start of this version replaces each proxy once.
- An omp chat that is open keeps the models it started with; a new one has the new ones.
- An agent can send any id after the stand-in, but LiteLLM knows only the keys of its owner's accounts.

Measurements: [accounts-and-models.md](../research/accounts-and-models.md#14-accounts-in-running-sandboxes).
