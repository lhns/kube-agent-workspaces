# Test results: LiteLLM

Run on 2026-12-22 with a fake provider, on a shared remote Docker host, each container capped at 3 GB and 2 CPUs. No real API key was used. The scripts are in [test/litellm](../test/litellm/README.md). The questions are the open points of [ADR 0018](adr/0018-litellm-for-paid-models.md).

LiteLLM `v1.114.2`, `ghcr.io/berriai/litellm@sha256:bbd6a42197374609fba9da8ca2e4a48d96cae2c60662d94ecd4627fe3481bec3`, the latest stable release on that day (GitHub's latest, and the same digest as `main-stable`), with PostgreSQL 17.12. No licence was set. The only licence-gated feature touched was `/key/regenerate`, which refuses without one.

Spend is counted and budgets hold in normal use. These break that or leak, and the chart must close them:

- **A request field makes a call free.** With `"custom_llm_provider": "openai"` in the body, any key gets a call counted as $0, so a budget never fills. For a model without `api_base`, the same field **sends the configured provider key and the prompt to the other vendor**.
- **A default workspace key can mint keys** with every model and no budget of their own, and can list all users with their email addresses.
- **Team keys ignore the user's budget.**

| Question | Answer | Evidence in `test/litellm` |
| --- | --- | --- |
| 1. Is spend counted? | exact when the provider reports usage; estimated or $0 when it doesn't | `q1.py` |
| 2. How far over a budget? | about one call; a crash or database outage loses calls | `q2.py`, `q2-parallel.py`, `q2-restart.sh` |
| 3. What does the client see? | 422 with a clear message; OpenCode and omp stop without retrying | `q2.py`, `q3.sh` |
| 4. Unpriced models? | $0 by default; a setting refuses them | `q4.sh` |
| 5. Keys? | own value, fields kept, deletion keeps spend | `q5.py`, `q5-again.py`, `q5-delete.py` |
| 6. Budget across a user's keys? | yes, but not for team keys | `q5.py` |
| 7. Resources and Postgres outage? | about 1 GiB; calls pass briefly, uncounted | `q7.sh` |
| 8. Outbound connections? | only the price list; can be switched off | `q8.sh` |
| 9. What can a workspace key reach? | too much by default; `key_type: llm_api` closes most | `q9*.py`, `q9-vendor.sh` |

One call of the mock is 4,000 uncached and 6,000 cached input tokens and 2,000 output tokens, 500 of them reasoning. LiteLLM's price for DeepSeek V4 Pro makes that $0.013464 at peak and $0.006732 off-peak. It follows DeepSeek's off-peak hours, while `/model/info` shows the peak price only. All runs were off-peak.

## Answers

### 1. Is spend counted?

| Case | Counted | Evidence |
| --- | --- | --- |
| Not streamed | exact | $0.006732, cached tokens at the cached price, reasoning inside output |
| Streamed, with or without `include_usage` | exact | LiteLLM asks the provider for usage itself |
| Client disconnects, not streamed | exact | the provider finishes and LiteLLM counts it |
| Client disconnects mid-stream | **estimate** | LiteLLM's own token count of the prompt and of the text sent so far, all input at the uncached price; 5,010 input tokens for a prompt of 5,000 words |
| Upstream fails or stalls mid-stream | **estimate** | as above |
| Upstream sends no usage, streamed | **estimate** | 11 input, 9 output tokens |
| Upstream sends no usage, not streamed | **$0** | |
| Upstream HTTP 500 | $0 | tried 3 times |

A spend log row is named after the provider's response id. While the mock sent the same id each time, rows were dropped without an error.

### 2. How far can spend go over a key's budget?

The budget here is 2.5 calls.

| Case | Result |
| --- | --- |
| Sequential, back to back, 2 s apart, or streamed | 3 calls pass, spend 1.2 × budget: over by less than one call |
| 10 or 30 parallel streams | 1 passes, the rest get 422. With a budget of half a call, 1 passes: over by one call |
| `docker restart` | spend kept, still refused |
| `docker kill` right after 3 calls | only 1 was written. 2 more passed; 5 calls reached the provider, 3 are counted |
| Visible in `/key/info` | 6 s when measured; other reads still showed nothing after 12 s. The writer runs every 15 s, plus up to 10 s |
| `budget_duration: 30s` | accepted again after 627 s. Budgets are reset by a job that runs every 10 minutes |

Parallel calls don't overshoot because each call in flight **holds** the price of its `max_tokens` (32,768 output tokens if it sends none). That also refuses calls while there is room:

| Budget | Parallel calls | Passed |
| --- | --- | --- |
| $0.20 (30 calls) | 10, no `max_tokens` | 4 |
| $1.00 (149 calls) | 20, no `max_tokens` | 16 |
| $2.00 | 20, no `max_tokens` | 20 |
| $0.20 | 10, `max_tokens: 500` | 10 |
| $0.20 | 10, `max_tokens: 200000` | 1 |

### 3. What happens when the budget is used up?

The client gets HTTP **422**, not 429, without retry headers:

```json
{"error":{"message":"Budget has been exceeded! Key=key (sk-...mzBQ) Current cost: 0.020195999999999992, Max budget: 0.01683","type":"budget_exceeded","param":null,"code":"422"}}
```

A used-up user budget gives the same status and type, but the message names the user: `ExceededBudget: User=bob-personal over budget. Spend=…, Budget=…`.

On some refused streams "Current cost" includes the hold, so it is higher than the key's spend, and `Key=` shows the key's hash.

| Harness | Budget left | Budget used up |
| --- | --- | --- |
| OpenCode 2.6.6, `opencode run` | answers; 2 calls (title and answer), both counted | prints `Error: Budget has been exceeded! …`, exit 1 after 8 to 21 s, 2 requests |
| omp 19.8.8, `omp -p` | answers; 1 call, counted | prints `422 Budget has been exceeded! …`, exit 1 after 9 s, 1 request |

Neither retries.

Both harnesses stream, and their calls are counted. What they send as the output limit sets the hold:

| Call | `max_completion_tokens` | Hold, off-peak / peak |
| --- | --- | --- |
| OpenCode, answer | 256,000 | $0.51 / $1.01 |
| OpenCode, title | none | $0.06 / $0.13 |
| omp | 32,000 | $0.06 / $0.13 |

A first call passes even if its hold is more than the budget: OpenCode answered 3 of 3 times with a $0.10 budget. Calls made meanwhile are refused.

### 4. Models without a price

| Configuration | Unpriced model |
| --- | --- |
| Default | counted as **$0**. A key that is already used up is refused |
| `input_cost_per_token`, `output_cost_per_token` on the model | counted with them ($0.014 as computed) |
| Both set to 0 | free, and **a used-up key may still call it** |
| `litellm_settings.block_requests_for_models_without_pricing: true` | **403**, streamed or not |

The last setting fails closed. It does not stop the request field of question 9.

### 5. Keys

| Question | Answer |
| --- | --- |
| Can the caller choose the value? | yes, if it starts with `sk-`; `sk-a` gives 400 |
| Do `metadata`, `user_id`, `team_id` survive? | yes. A `team_id` that doesn't exist is accepted |
| Registering the same value again | with the same `key_alias`: 400, aliases are unique. With another alias or none: **200 and nothing changes**, although the response shows the new fields |
| After `/key/delete` | calls get 401. `/key/info` still answers, with `status: deleted` and the spend. Spend logs stay. Deleting again gives 404 |
| Registering a deleted value again | works, with spend 0 |
| Does deleting a key free the user's budget? | no. The user's spend stays, and a new key of a used-up user is refused |
| Raising `max_budget` on a used-up key | the next call passes, 0.9 s later. Lowering it refuses at once |

### 6. One budget across a user's keys

Yes, `max_budget` on the user (`/user/new`), free. Two keys share it, a new third key is refused too, and raising it works at once.

It does **not** apply to keys with a `team_id`: two team keys of the same user spent 3.6 × the user's budget and were never refused. A key whose `user_id` was never created has no user budget. A key that a workspace key mints is a personal key of the same user, so the user budget should hold for it too (not tried with a minted key).

### 7. Size, start and Postgres

| | LiteLLM | PostgreSQL |
| --- | --- | --- |
| Image | 2.71 GB | 310 MB |
| Memory, idle | 870 to 950 MiB (1.1 GiB after the other tests) | 58 to 72 MiB |
| Memory, 20 parallel streams | 1.0 GiB | 70 MiB |
| CPU, idle and loaded | 0.4 %; 40 to 70 % of one core | under 0.2 % |

20 streams repeated for 60 s gave 133 calls, all 200. LiteLLM took **1.8 to 4.3 minutes** to start, also with a migrated database. This host is shared and was nearly full, so measure that again on the cluster.

With Postgres stopped:

| Key | Default | `allow_requests_on_db_unavailable: true` |
| --- | --- | --- |
| Used just before, right after the stop | passes | passes |
| Not used before | 503 | passes |
| Not a key at all | 503 | **passes** |
| Used up | 422 | 422 |
| Any of them, 90 s later | 503 | 503 |

**A call that passed during an outage was not added to the key's spend**, also not later: after an outage of about 20 s, which spanned one of the writes, a key with two calls still showed one 3 minutes on. Its spend log row was written. Calls with keys that weren't looked up before left nothing.

### 8. Outbound connections

Captured with tcpdump from before LiteLLM's first packet until two minutes after it was ready, with one call in between.

| Setup | Outside hosts contacted |
| --- | --- |
| Default | `raw.githubusercontent.com` (one TLS connection), for the price list from LiteLLM's `main` branch |
| `LITELLM_LOCAL_MODEL_COST_MAP=True` and the four other `LITELLM_LOCAL_*` switches in [q8.sh](../test/litellm/q8.sh) | none |

No telemetry host appeared. On an `--internal` Docker network LiteLLM starts and serves calls, with the default settings too (the fetch fails after 3 tries and the bundled list is used) and with the switches. The bundled and the fetched list give the same price for this model.

By default, then, prices change whenever LiteLLM's `main` branch does.

### 9. What a workspace key can reach

The key belonged to an `internal_user` and had one model. All `GET` routes in `/routes` were tried.

Refused: other models (also `/v1/completions`, `/v1/embeddings`, `/openai/…`), other users' keys and spend, `/key/update`, `/key/regenerate`, reset of its own spend, block or delete of others' keys, `/user/new`, `/user/update`, `/team/new`, `/model/new`, `/config/update`, `/global/spend*`, `/metrics`, `/settings`. None of the spend routes showed another user. No `GET` route that answered showed another model, except those below.

Allowed, and unwanted:

| What | Result |
| --- | --- |
| `POST /key/generate` with `{}` | 200: a key of the same user with **every model and no budget**; it called the unpriced model |
| `POST /key/delete` for another key of the same user | 200 |
| `GET /health` | 200, and it **calls the provider** |
| `GET /model/info` | shows `api_base` |
| `GET /v2/model/info` | **every model** with its `api_base` |
| `GET /user/filter/ui` | **every user with id and email address** |
| `GET /public/litellm_model_cost_map`, **without any key** | names the upstream model of a configured deployment (`openai/kaw-unpriced`) |

With `"allowed_routes": ["llm_api_routes"]` or `"key_type": "llm_api"` on the key, all `/key/*`, `/user/info`, `/user/filter/ui`, `/v2/model/info`, `/spend/keys`, `/spend/users` and `/health` give 403. Chat, models, `/model/info` and its own `/spend/logs` still answer, and so do `/v1/files`, `/v1/batches`, `/v1/agents` and `/mcp/*` routes, whose use was not looked into. The public cost map stays public.

| Field in the request body | Result |
| --- | --- |
| `api_base`, `base_url`, `extra_body.api_base`, `fallbacks` with one, `user_config`, `input_cost_per_token` | refused (401), nothing reached the second mock |
| `custom_llm_provider: "openai"` | **accepted, counted as $0**, streamed or not |
| `api_key` | **accepted** and sent to the provider instead of the configured key; counted |
| `model_info`, `base_model`, `litellm_provider`, `metadata`, `tags`, `mock_response` | accepted, counted as usual |

With `custom_llm_provider: "openai"` and a model whose address comes from the provider's default, the canary standing in for OpenAI received the request with the DeepSeek key ([q9-vendor.sh](../test/litellm/q9-vendor.sh), on a network without a way out, both addresses set by environment variables). Without the field the request went to DeepSeek's. A model with `api_base` in the configuration stayed at that address.

A pre-call hook of ten lines ([hook.py](../test/litellm/hook.py), free) refused `custom_llm_provider` with 400 and left normal calls working.

## What this means for ADR 0018

Proposed changes; the ADR is not edited.

- LiteLLM with Postgres holds as the choice. Budgets per key and per user work in the free version.
- **Workspace keys** get `key_type: llm_api`, a `models` list, a `user_id`, and **no `team_id`**. The controller creates the LiteLLM user with `max_budget` before the first key.
- **Configuration:** `api_base` on every model, `block_requests_for_models_without_pricing: true`, never a price of 0, never `allow_requests_on_db_unavailable`, and a hook that refuses `custom_llm_provider` and `api_key`. Better: an allow-list of request fields, because one such field was found by trying a few. Only the `custom_llm_provider` part of the hook was tested.
- **The controller's retry** can't rely on `/key/generate`: it must look the key up first, and compare budget, models and user.
- Replace "Models without a price count as $0, so only models with a known price are offered" with the blocking setting.
- **A budget is a soft limit** in three cases: estimates for broken streams, calls lost on a crash or a database outage, and resets up to 10 minutes late. It also refuses parallel calls before it is used up, so budgets should be several dollars: one OpenCode call holds up to $1.
- Set `LITELLM_LOCAL_MODEL_COST_MAP=True` and the other switches, so prices change only with the pinned image and LiteLLM needs no way out except to the providers.
- The chart needs about 1 GiB for LiteLLM, and startup probes that allow several minutes.
- The CI should run the Q9 tests against every new LiteLLM version before the pin moves.

## Not proven

- Nothing was run against a real provider, and nothing at the peak price. The usage format, what DeepSeek bills for a broken stream and its off-peak hours are taken from the mock and LiteLLM's price list.
- `/v1/messages` and `/v1/responses` were tried only with translated models (below).
- A budget that runs out in the middle of a harness session, parallel subagents, and the harnesses inside Paseo.
- More than one LiteLLM replica, Redis, and many keys or users.
- A search for other request fields that change the price. Only `openai` was tried as the other vendor.
- The monthly reset of a user budget.
- Outbound connections after the first few minutes, and from the Admin UI in a browser.

## The routes of Claude Code and Codex

Added later: sandbox keys may call `/v1/messages`, `/v1/messages/count_tokens` and `/v1/responses`. `test/litellm/routes.sh` runs the chart's filter and `q9-workspace.sh` against a mock that offers only chat completions; `hack/e2e.sh` runs the latter through a sandbox's proxy. e2e was not run when this was written.

### What LiteLLM does with `allowed_routes`

From its source (`matches_prefix`), it takes each entry as a prefix. So a key allowed `/v1/responses` may also call `/v1/responses/{id}`, its `cancel`, `input_items` and `compact`, and open the websocket on `/v1/responses`, whose frames no filter sees (with the master key the upgrade answers 101). The filter therefore refuses, for every key but the master key, anything at or under a model call that it has no list for, and every other request that would change something. Expect the LiteLLM admin UI, which logs in with a key of its own, to be unable to write; not tried.

### What the harnesses send (Claude Code 2.1.354, Codex 0.179.0)

| | Fields | Notes |
|---|---|---|
| Claude Code | `context_management`, `max_tokens`, `messages`, `metadata`, `model`, `output_config`, `stream`, `system`, `thinking`, `tools` | `?beta=true`; `metadata` is `{"user_id": <JSON string>}` |
| Codex | `client_metadata`, `include`, `input`, `model`, `parallel_tool_calls`, `prompt_cache_key`, `reasoning`, `store`, `stream`, `text`, `tool_choice`, `tools` | tools of type `function`, `custom`, `namespace`, `tool_search` (client) and, by default, `web_search` |

Codex needs `web_search = "disabled"`: with its defaults every request is refused. LiteLLM takes `metadata.user_id` as the end user and as a source of a session id, and merges `metadata.tags` into the tags, so only `user_id` as text passes.

### Results

- Every other field, tool type, content block and spelling of the path tried is refused: `routes.sh` on 2026-12-24 printed 291 checks, all passed.
- A tool call and its result go through both routes, streamed and not, to the chat completions of the mock.
- A call on each of the three routes, streamed and not, costs $0.014 on the key and on its user. A used-up key or user budget refuses all three (HTTP 422), another model is refused with 403, `count_tokens` is free and estimated locally.
- Claude Code and Codex each ran a shell command and reported its output, through LiteLLM from the workspace image.

| Unknown model name | Default | Setting |
|---|---|---|
| Claude Code, context | 1,000,000 (warns `unrecognized_model`) | `CLAUDE_CODE_MAX_CONTEXT_TOKENS` |
| Claude Code, output | `max_tokens` 32000 | `CLAUDE_CODE_MAX_OUTPUT_TOKENS` |
| Codex, context | 258,400 (warns about fallback metadata) | `model_context_window` (128000 gives 121,600) |
| Codex, output | no `max_output_tokens` sent | |

Codex's tools took 17k characters with an unknown name, not the 155k tokens LiteLLM's documentation warns of; no MCP servers were configured.

Against the filter as it was before, a `Host` header such as `x/?a=1` changed nothing, and `?custom_llm_provider=openai` was accepted (200) with the usual price and destination. Query strings are now refused.

### Upgrades

LiteLLM starts the new pod first, and the old one serves for minutes without the new filter, while the controller is already new. It would open the routes unfiltered, so it first sends a field no filter allows to `/v1/messages` and adds them only once that is refused by name. The filter of the release before answers that probe differently (checked). An old pod may still answer for some seconds beside a new one, so the controller also waits until LiteLLM's rollout is complete before it probes (tested with a fake cluster only).

### What a message may carry

For Anthropic models LiteLLM builds blocks of the provider's request out of keys of a message (`thinking_blocks`, `provider_specific_fields`), so a key could have made the provider fetch any address or read stored files. Shown against the earlier filter with LiteLLM's translation code (1.114.2); the released filter doesn't look into messages either. The filter now allows each role a list of keys, and Responses items a list per type. The client's `anthropic-beta` header only reaches Anthropic-family providers, and what a beta unlocks needs a field or a block that the filter refuses, so it passes.

### The four harnesses of the image

Against the final filter (2026-12-24), OpenCode, omp, Claude Code and Codex each ran one shell command through Paseo and reported its output. The mock sends thoughts with the call, so each sent them back with the result. Claude Code and Codex ran as the entries `harnesses` makes, also with a stand-in sign-in of the user's in their home, which stayed as it was. Codex found the model in the catalog written for it and counted 121,600 tokens of context.

At its first task omp also sends about twenty requests that are refused with 400 (`chat_template_kwargs`, `enable_thinking`, `reasoning`, `thinking`, and `reasoning_effort`, which LiteLLM won't translate on chat completions); its task is not affected.

## Question 10: what accounts per user would rest on

`test/litellm/q10.sh` (2026-12-24): LiteLLM 1.114.2 with the chart's filter, models added while it runs, a mock, and a fake Anthropic API with a made-up setup-token. No real provider was called.

| | Question | Result |
|---|---|---|
| a | A key with `aliases` and `models` of one account | Works on all three routes and `count_tokens`: the alias and the full name reach the model. Another user's model, an alias pointing at it and a shared model the key doesn't name get 403. `/v1/models` lists only the key's model and its alias |
| b | A model added with `/model/new`, its key changed, a restart, `os.environ/` in it | Both the model and the changed key apply at once and survive a restart. **`os.environ/` in `api_key` or `api_base` of a stored model is resolved**: a secret of LiteLLM's environment reached the provider, and a key reached a server named by a variable. Whoever builds the parameters from a user's input must refuse such values |
| c | Which prefix serves all formats from chat completions only | `custom_openai/` and `lm_studio/`, all three routes, streamed and not. `openai/` sends `/v1/messages` and `/v1/responses` to the server's `/responses`; `hosted_vllm/`, `litellm_proxy/` and `openrouter/` send `/v1/responses` there (seen unstreamed; where a failed call left the model cooling down, the other cells show nothing, as with `deepseek/` on `/v1/responses`); `deepseek/` sends `/v1/messages` to `/anthropic/v1/messages`; `openai_like/` serves none |
| d | Spend of a second user `x.own` against `x`'s budget | None: the key and `x.own` had 0.084, `x` had 0 |
| e | A setup-token as an `anthropic/` key | Sent as bearer token, no `x-api-key`. Body unchanged (system, tools, thinking, effort, context management, cache marks with `ttl`). The client's `anthropic-beta` passes and `oauth-2025-04-20` is added. Chat completions and Responses reach `/v1/messages` too. A 429 is tried 3 times and arrives without `retry-after`; a good call right after works. After one 401 the model cools down: the next calls get 429 "no deployments available" |
| f | A word of a prompt in the database and the log | Stored by a successful call: nowhere. **A provider error that quotes the prompt stores it**, in `metadata` of `LiteLLM_SpendLogs`, and writes it to the log with its trace |
| g | Claude Code and Codex do a tool task | both do (above) |

## Accounts: what question 10 left open

`test/litellm/accounts.sh` (2026-12-25): the same LiteLLM with the chart's filter and the settings of `accounts.enabled`, a mock as the only provider.

| Question | Result |
|---|---|
| Two accounts of one vendor, the same model name, one sandbox | Each account's key reaches its own secret on all three routes; answers name the plain model. The other account's full name gets 403 |
| A new deployment, a restart, an emptied database | Usable at once and after a restart. An emptied database forgets keys and deployments; registering both again brings them back |
| `/model/new` with an id that exists | 500, no second deployment. After delete and new, or a patch of the key, the old secret never reaches the provider again |
| `max_budget: 0` | means nothing may be spent (422). A user or key without a budget must leave the field out |
| A model without a known price | refused (403); with a price of 0 it passes |
| A wrong key | By default the deployment cools down and answers 429 "no deployments available"; with `cooldown_time: 0` and `num_retries: 0` the vendor's 401 arrives, from one call |
| `/health/test_connection` | 200 with `status` `success` or `error`; the error text begins with LiteLLM's exception: `AuthenticationError`, `NotFoundError`, or "Connection error" |
| Where the prefixes send the three formats | `anthropic/` all to `/v1/messages`; `openai/` chat to `/chat/completions`, the rest to `/responses`; `deepseek/` messages to `/anthropic/v1/messages`, the rest to chat; `openrouter/` responses to `/responses`, the rest to chat |

Spend under a second user `<user>.own` leaving `<user>`'s untouched is question 10d, above. The made-up secrets are in no line of LiteLLM's log after successful calls; a provider error that quotes the prompt is stored and logged (question 10f).

The controller's Go client against the same LiteLLM (`internal/llm/live_test.go`):

- `/model/delete` answers 400, not 404, for a deployment that is gone already.
- `/model/info` has no price for a model that LiteLLM doesn't know, and 0 for one registered so.
- A call to a registered model at the list price, with an account's key under `<user>.own`, was
  counted on the key and on `<user>.own` ($0.006732 both) and $0 on `<user>`.

The price list that comes with the pinned LiteLLM (read without network) has every suggested
model except `anthropic/claude-opus-5-6` and `anthropic/claude-sonnet-5-6`, which the list it
downloads does have. The controller sends their prices from the vendor's page.

## What current Claude Code sends

Added 2026-12-26 with Claude Code 2.1.354, Codex 0.179.0, OpenCode 2.6.6 and omp 19.8.8, LiteLLM 1.114.2 and stand-ins for the vendors. The four Claude models we offer were each run in the five modes of Paseo with tool calls, a subagent, tool search, web search and an image; Opus also through a change of mode and model, `/context` and `/compact`. No real account was used.

What the filter refused before, and what it does now ([ADR 0037](adr/0037-anthropic-accounts-get-all-of-claude-code.md)):

| Field | What it is | Checked | Why it is safe |
|---|---|---|---|
| `messages[].output_config` | [effort from this message on](https://platform.claude.com/docs/en/build-with-claude/effort-per-message), in every mode; its `content` may be empty | system messages only, `effort` only, as text | the same as the effort of the request; the answer's tokens are counted |
| `safeguards` | [auto mode's question](https://code.claude.com/docs/en/llm-gateway-protocol#beta-header-and-body-field-pairs) whether a tool call is dangerous, also sent in plan mode | a list of `{type: "dangerous_tool_use", classifier_context: {…}}`, `/v1/messages` only | text for Anthropic's classifier (folder, Git state, rules); names no address, file or model. LiteLLM acts on it only with `safeguards_classifier_model`, which the chart doesn't set |
| tool `web_search_20250305` | Claude Code's WebSearch, a request of its own | its known keys and their types; only for a user's own Anthropic account, and only if a subscription covers it or it has a price | costs $10 per 1,000, counted; nobody but the account's owner pays |

All else was allowed already: `defer_loading`, `tool_reference`, `thinking.display`, system messages, `clear_thinking`, `count_tokens`. Codex, OpenCode and omp had no request refused, Codex's reviewer included.

What LiteLLM does with them (`test/litellm/unchanged.sh`, which records the harnesses' requests and replays them):

- To an `anthropic/` model the body arrives field for field and the answer comes back event for event, with `safeguard_results` and the tools' ids, streamed and not. This holds for Opus 5.6 and Sonnet 5.6, which LiteLLM's list doesn't know.
- All `anthropic-beta` values arrive on `/v1/messages`, sorted and with `oauth-2025-04-20` added. LiteLLM has a list of them, but applies it only to other providers. On `count_tokens` it sends only its own.
- To a model with only chat completions LiteLLM drops both new fields. Auto mode then refused every shell command, "its safety check does not run for this session", as it did before this change. With `CLAUDE_CODE_AUTO_MODE_SERVER=0`, which entries for other vendors now have, Claude Code asks the session's model itself and the command runs. That ends on February 16, 2027. LiteLLM can judge in Anthropic's place with a model named in `safeguards_classifier_model` (not tried).
- Two searches cost $0.02 more than the same call without, on each of the four models, streamed and not. A price sent with the model must be sent together with its token prices: alone LiteLLM ignores it. So the filter refuses a search with a key and a model without a search price: Haiku 4.5, which its list has without one, and models it doesn't know.
- An answer that pauses in the middle of a search (`pause_turn`) isn't continued by Claude Code, so no search blocks come back in a request.
- A subagent's result is judged by a request of Claude Code's own to `claude-sonnet-5`, which no account offers: LiteLLM answers 403, and Claude Code goes on with the session's model.

WebFetch is no tool of Anthropic's servers: Claude Code fetches the page itself, after asking `api.anthropic.com` about the domain. No harness sends the server's `web_fetch`, so it stays refused. The path `/v1/messages/evaluate_safeguards`, which is in Claude Code's binary, was never called; LiteLLM doesn't have it, and the filter refuses it.

Only a real account can show that Anthropic answers `safeguards` and web search for a setup token.

`test/harness-requests/check.sh` runs an image's harnesses in Paseo against the filter in about a minute. Against the filter as it was before, it fails with the refusals seen in use.
