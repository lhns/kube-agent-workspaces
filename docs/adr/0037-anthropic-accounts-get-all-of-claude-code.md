# 0037 Anthropic accounts get all of Claude Code

Status: Proposed (2026-12-26)

Replaces "No tool that runs at a server" of [0018](0018-litellm-for-paid-models.md) for users' own Anthropic accounts. Extends [0031](0031-accounts-belong-to-users-litellm-uses-them.md).

## Context

LiteLLM's filter allows known fields only, because one unknown field can make a call free or send the key elsewhere. Current Claude Code sends more than it knew: the effort of single turns, and in auto mode `safeguards`, with which Anthropic judges tool calls beside its answer. Refused, Claude Code drops all newer features and says so. Without `safeguards`, auto mode's checks end on [February 16, 2027](https://code.claude.com/docs/en/auto-mode-classifier-billing#when-the-fallback-ends). Anthropic [advises gateways](https://code.claude.com/docs/en/llm-gateway-protocol#forward-as-open-lists) to pass everything.

## Decision

- The filter stays a list of what is allowed. `safeguards` and `output_config.effort` of a system message are on it.
- What `safeguards` says about the sandbox isn't looked into. It is text for Anthropic's classifier, and its keys change with every version.
- Web search at Anthropic passes only if the key's model is a user's account (`u/…`) at Anthropic, and the search is covered by a subscription or has a price. It never passes for the administrator's models. Only the version Claude Code uses, `web_search_20250305`: later ones also run code there.
- The `anthropic-beta` header passes unread: what a value unlocks needs a field or tool that the filter refuses.
- The image's CI runs its Claude Code, Codex, OpenCode and omp against the filter and fails when a request is refused.

## Consequences

- An update of an agent that sends something new fails in CI. Someone decides about the field first, so updates can wait on that.
- A search costs an API key's owner $0.01, counted by LiteLLM at the price in its own list, or the one the controller sends with the model's.
- With a key, models without a known search price can't search, though Claude Code offers it.
- LiteLLM's `safeguards_classifier_model` stays unset: with it LiteLLM judges for vendors other than Anthropic, with a model of the administrator. Without it auto mode refuses most commands with their models from February 16, 2027; until then a setting makes Claude Code judge with the model itself.

Details: [test results](../test-results-litellm.md#what-current-claude-code-sends).
