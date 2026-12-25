# 0031 Accounts belong to users, LiteLLM uses them

Status: Proposed (2026-12-25)

Supersedes [0009](0009-subscription-logins-stay-in-the-pod.md) for accounts added this way. A sign-in inside a sandbox stays possible, uncounted.

## Context

A sign-in belongs to one sandbox today, so every new project asks again, and a second subscription has no place. Users also want their own API keys. Costs should be counted whenever possible, for subscriptions too.

## Decision

- An `Account` object per subscription or API key, owned by the `User`. Its secret is in a Secret of its own, never in the object and never in a sandbox.
- The controller registers each account in LiteLLM as models that only its user's sandboxes may call. A sandbox gets one stand-in key per account, so costs are known per account.
- A user can have several accounts of the same vendor, and chooses one with the model.
- First come API keys of known vendors and a pasted Claude setup-token. A sign-in dialog for accounts, ChatGPT and other servers follow.

## Consequences

- LiteLLM and the controller can use everyone's accounts, and LiteLLM becomes needed for every agent.
- LiteLLM resolves values such as `os.environ/…` itself, so gateway and controller refuse them in anything a user enters.
- Costs of a user's own accounts don't use up the administrator's budget.

Details: [accounts-and-models.md](../research/accounts-and-models.md).
