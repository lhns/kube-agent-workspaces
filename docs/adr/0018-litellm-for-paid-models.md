# 0018 LiteLLM for paid models, one key per workspace

Status: Accepted (2026-12-22). For Anthropic accounts, [0037](0037-anthropic-accounts-get-all-of-claude-code.md) replaces "No tool that runs at a server".

## Context

Costs should be visible per workspace, project and user, and stop at a limit. Users also want keys for tools outside, such as IDEs. Paseo offers no model API.

## Decision

The chart brings its own LiteLLM with Postgres, optional. It alone holds the provider keys. The controller creates one LiteLLM key per workspace, for the owner's LiteLLM user, and gives it only to that workspace's proxy. `spec.budget` limits a workspace, and each user has a limit across everything. The controller copies the spend into the workspace's `status`.

An IDE key is the same thing without a workspace: a key of that user with an expiry, a budget and a list of models.

Claude and ChatGPT subscriptions don't go through LiteLLM and are never offered as an API key. Anthropic's terms don't allow routing requests through plan logins for others.

## Consequences

- Project cost is the sum over workspaces with the same repository. This avoids key tags, which LiteLLM sells as a paid feature.
- iron-proxy can't make exceptions to its blocked address ranges. The controller has to generate ranges that leave out only LiteLLM's address.
- Models without a price in LiteLLM count as $0, so only models with a known price are offered.
- Deleted keys stay in LiteLLM's archive with their spend. Keys of workspaces that no longer exist are swept up regularly, so no finalizer is needed.
- The key is stored first and registered after, so a crash leaves no unknown key.
- Subscription usage is shown separately and never added to the costs.
- IDE keys leave the cluster, so they come last.

## Checked with LiteLLM 1.114.2

The [test](../test-results-litellm.md) with a fake provider confirms the decision and adds these conditions:

- Workspace keys have `key_type: llm_api`, a list of models and a user, and no team: a default key can create keys without a budget, and team keys ignore the user's limit.
- Every model has a fixed `api_base`, and a hook lets only known request fields through. Otherwise one field makes calls free, and for a model without `api_base` sends the provider's key to another vendor.
- Models without a price are refused by a setting instead of left out by hand.
- Registering an existing key again changes nothing and reports success, so the controller looks it up first.
- A limit is soft: a crash or database outage loses calls. It also refuses parallel calls early, so limits should be several dollars.
- LiteLLM needs about 1 GiB of memory and several minutes to start.

Still open: real providers. The path through the workspace's proxy is tested by `test/litellm/q9-workspace.sh`.

## Claude Code and Codex

Workspace keys may also call `/v1/messages`, `/v1/messages/count_tokens` and `/v1/responses`. Consequences:

- The filter is the gate, not the key's `allowed_routes`: LiteLLM reads those as prefixes, so it also refuses everything under them, the websocket of `/v1/responses` included.
- Its lists of fields and tool types follow the harness versions in the image; check them when a version changes.
- No tool that runs at a server, web search included: Codex needs `web_search = "disabled"`, and Claude Code's WebSearch fails.
- The controller opens the new routes only once LiteLLM refuses a probe field, because an upgrade's old LiteLLM keeps serving without the filter.
- A server that offers only chat completions needs a `custom_openai/` model; see the test results.
