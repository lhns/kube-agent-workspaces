# 0018 LiteLLM for paid models, one key per workspace

Status: Proposed (2026-12-22)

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

Open until tested: whether streamed calls of every harness are counted, how far parallel calls exceed a budget, what a user sees when it's used up, and LiteLLM's memory use.
