# Accounts and models: one design

**How far to trust this:** I read source only and ran nothing. LiteLLM facts are from tag v1.114.2, the version the chart pins. "Test n" points to the experiments in section 12. Sizes are estimated lines. `LL/` = `https://github.com/BerriAI/litellm/blob/v1.114.2/litellm/`, `$R` = `(this repository)`. Line numbers are HEAD f24ede6.

## 1. Decisions

1. **Your rule holds.** LiteLLM makes all model calls, for subscriptions too. iron-proxy stays the only way out of a sandbox. The controller also contacts OpenAI's login server, to refresh ChatGPT logins.
2. **One `Account` object and one Secret per account.** This covers Claude, ChatGPT and API keys. The controller registers each account in LiteLLM as models only that user's keys may call.
3. **Claude: store the setup-token as the deployment's key**, not per request.
4. **ChatGPT: store only the access token in LiteLLM.** The controller is the single refresher.
5. **One stand-in per account in a sandbox, not one in total.** This is my one change to your rule. It gives three cost kinds without extra logic, and clean model names.
6. **Build own API keys first.** The same form can take a pasted Claude setup-token, so Claude subscriptions work before any sign-in pod exists.
7. **Two things must come before any stored account:** a wider request filter (section 4) and the right provider prefix (section 5).

## 2. Where a key goes

I confirm your proposal, with one change: with LiteLLM on, subscriptions go through LiteLLM too, because costs should always be tracked.

| Mode | Who uses the secret | Costs | Agent can read it | When |
|---|---|---|---|---|
| `litellm` | LiteLLM | yes | no | default when `litellm.enabled` |
| `proxy` (the owner's "direct", in our installation) | iron-proxy swaps a placeholder at the vendor's host | no | no | LiteLLM off |
| `host` | the harness's own configuration | no | **yes** | plugin on a Paseo without our backend |

**Where it is set**
- Chart value `accounts.mode`, passed to the controller. `GET accounts` reports it.
- The plugin needs no setting. If an account store answers its page event, it uses the store; otherwise it uses `host`.
- A plugin setting would only be a default, because the user controls their own home server. The backend must enforce the mode.
- `host` mode can't be prevented: anyone can write a key into their own sandbox.

**`proxy` mode**
- An account is rendered like a grant with a Secret (`$R\internal\render\proxy.go:99-131`).
- The sandbox must be allowed to reach the host, and only the administrator opens hosts.
- The harness must speak the vendor's own format. Nothing is translated.

**`host` mode**

| Harness | Written through Paseo's `config.patch` |
|---|---|
| Claude Code | entry with `extends: claude`, `ANTHROPIC_BASE_URL`, `ANTHROPIC_API_KEY` or `ANTHROPIC_AUTH_TOKEN` |
| Codex | `extends: codex`, `OPENAI_BASE_URL`, `OPENAI_API_KEY`; the server must offer the Responses API |
| OpenCode | `extends: opencode`, `OPENCODE_CONFIG_CONTENT` |
| omp | known vendors by variable; others later |

- The key then sits in clear text in that host's `~/.paseo/config.json`, per host and not per user.
- Show: "Agents on this host can read this key."
- If the host is blocked, show: "This sandbox may not reach api.example.com. Ask your administrator."

**The extra hop**
- Today's shared models already go sandbox, iron-proxy, LiteLLM, vendor.
- iron-proxy passes event streams on chunk by chunk (`internal/proxy/proxy.go:754, 1051` at v0.65.0).
- I expect no noticeable delay, but nobody has measured it (test 7).
- Without that hop, the sandbox would hold a real LiteLLM key.

## 3. How it works in LiteLLM

**Models**
- One deployment per account and model, named `u/<User object>/<account id>/<model>`.
- The controller creates it with `/model/new`, using our own `model_info.id`. It works at once, without a restart.
- Needs `store_model_in_db: true` and `supported_db_objects: [models]`.
- Two deployments with the same name would share load, so names must be unique. Reserve `u/` in `$R\internal\config\config.go:302-343`, and refuse `*`.

**Keys, per sandbox**
- Today's shared key keeps the administrator's models and budget.
- One extra key per account, with two fields:
  - `models` lists only that account's names. LiteLLM **enforces** this with 403.
  - `aliases` maps `claude-opus-5-5` to `u/…/claude-opus-5-5`. LiteLLM checks the alias's *target* against `models` (`LL/proxy/auth/auth_checks.py#L5215-L5231`).
- Harnesses therefore see plain names, and Claude Code recognises its models.
- Neither needs a licence, as far as the source shows. Scoping a model to a *team* does (`model_management_endpoints.py#L2996-L2999`).

**What changes when**

| Event | Effect |
|---|---|
| Signed in again, key replaced, token refreshed | LiteLLM only; no proxy restart |
| Account added or removed | the user's proxies restart once; a running answer can break off |

Since then an account no longer touches the proxy at all, see section 14.

## 4. The filter comes first

`kaw_filter.py` checks only the chat routes. Opening `/v1/messages` and `/v1/responses` without extending it brings back question 9 of our own tests: a body field `custom_llm_provider` made calls free and sent the configured key to another host. Now a user's key would be behind it.

- **Allow list of top-level fields per route**, as today. The harness versions are pinned in the image, so check the list on every version change.
- Refuse `mcp_servers`, any `api_*` field and unknown `x-litellm-*` headers.
- LiteLLM's own guard already refuses `api_base`, but let `api_key` and `custom_llm_provider` through in our test.
- Also open `/v1/messages/count_tokens`.

**The next release opens these routes for the shared key. It needs this filter too.**

## 5. API keys: provider prefix and formats

Don't register custom servers as `openai/…`. LiteLLM would send both new formats to the server's `/responses`, which many don't have (`LL/llms/anthropic/messages/utils.py#L42`, `LL/utils.py#L11605`). The controller holds a fixed table:

| Preset | Prefix | Claude Code (`/v1/messages`) | Codex (`/v1/responses`) |
|---|---|---|---|
| Anthropic | `anthropic/` | native | translated |
| OpenAI | `openai/` | through Responses | native |
| DeepSeek | `deepseek/` | DeepSeek's own Anthropic endpoint | translated to chat |
| OpenRouter | `openrouter/` | translated, as far as I saw | native |
| Other | `custom_openai/` (test 4) | translated | translated |

**What translation keeps and loses**

| | Claude Code | Codex |
|---|---|---|
| Tools, streaming | translated | function tools translated; free-form tools become functions and are converted back |
| Thinking | becomes `reasoning_effort` | no detail checked |
| Caching | cache markers dropped except for Claude, Gemini and some Bedrock models; the provider's automatic caching may still work | the provider's own |
| Token count | endpoint exists; accuracy for other models not checked | n/a |
| Context size | assumes **1M tokens** for unknown names; set `CLAUDE_CODE_MAX_CONTEXT_TOKENS` | assumes 272,000 for unknown names; a model catalog can correct it |
| Web search | switch off with `disallowedTools: ["WebSearch"]` | hosted search depends on the provider |

LiteLLM's docs also warn that Codex sends all tool definitions for unknown names: about 155k instead of 13.5k tokens per request in their test. **So Codex with custom models works, but needs a catalog entry first.**

## 6. Claude subscription

**Decision: the setup-token is the `api_key` of the user's deployments.**
- LiteLLM recognises `sk-ant-oat…`, sends it as bearer and adds the OAuth beta header (`LL/llms/anthropic/common_utils.py#L745-L752`).
- The harness sets only `ANTHROPIC_BASE_URL` and `ANTHROPIC_AUTH_TOKEN=<stand-in>`.

**Why not per request** (`CLAUDE_CODE_OAUTH_TOKEN` plus `x-litellm-api-key`):
- Every proxy would hold the token, and each new sign-in would restart them all.
- It relies on a shared `anthropic/*` deployment. LiteLLM's docs describe a cooldown there: one user's limit gives others a 429.
- It stays the fallback if test 1 fails.

**What changes for Claude Code behind a gateway**

| | Effect |
|---|---|
| Model list | we write it into the Paseo entry |
| Prompt caching, effort, 1M | should pass for Claude models; test 1 |
| Web search | runs at Anthropic; the filter must let its tool through |
| Plan usage and limits | not shown; a limit appears as an error in the chat |
| WebFetch check, fast mode check | still call api.anthropic.com directly |
| Remote Control | off |

- Keep the vendor hosts open for now, because of the direct calls and as an emergency exit. A sign-in inside the sandbox then stays possible and untracked.
- Claude Code repairs some errors by their wording, so LiteLLM must pass error texts on unchanged.
- Switch off cooldowns and retries for account models, so the vendor's own message arrives.

## 7. ChatGPT

- LiteLLM's docs say one login per proxy. **The pinned source allows one per deployment**, in two ways (`LL/llms/chatgpt/responses/transformation.py#L97-L118`):
  - `chatgpt_auth_file`: LiteLLM refreshes and writes a file. That needs a shared writable volume, and I saw no lock around the refresh.
  - `api_key` = the access token: LiteLLM refreshes nothing. **Use this one.**
- The access token lasts about ten days, and each refresh token works only once. The controller refreshes after about eight days, saves the Secret first, then updates LiteLLM. If it crashes in between, two days remain to sign in again.
- LiteLLM puts its own Codex instructions in front of the prompt unless they are already there. `CHATGPT_DEFAULT_INSTRUCTIONS` can change them (test 2).

## 8. Costs

| Kind | LiteLLM user | Price | Shown as | Budget |
|---|---|---|---|---|
| Administrator's models | `<user>` | as today | "$4.20 of $20" | enforced |
| Own API key | `<user>.own` | LiteLLM's list, or the user's own figure | "$1.10, billed to you by DeepSeek" | none |
| Subscription | `<user>.own` | API list price | "1.2M tokens, about $9 at API prices, covered by your plan" | none |

- **Why a second LiteLLM user:** any real price counts against the key's and the user's budget. Under `<user>.own` we record dollars without using up the administrator's budget.
- **Why a key per account:** its spend is that account's cost in that sandbox, and existing code already reads spend per key.
- **ChatGPT models have no price** in LiteLLM's list, and `block_requests_for_models_without_pricing` refuses those. Set the price of the matching `gpt-…` model.
- **Unknown custom models:** offer an optional price field. Otherwise register 0 and show "No price known" with tokens only.
- A user's price should not change the administrator's price for the same model: LiteLLM keeps prices off the shared entry (`LL/types/utils.py#L4498`). Test it anyway.

## 9. Security

**Storing the key**
- The `Account` object never holds it.
- The gateway passes it to a small intake port on the controller. That port is reachable only from the gateway and needs a token from the chart. The gateway gets no rights on Secrets.
- The controller needs `patch` on Secrets, in addition to `create, get` (`$R\charts\kube-agent-workspaces\templates\rbac.yaml:13`).
- API errors must not repeat the body: today's `decode` returns its error text (`$R\internal\gateway\api.go:252-269`).

**Critical: refuse values starting with `os.environ/` or `oidc/`** in key, URL and model name, in both gateway and controller. LiteLLM resolves `os.environ/…` in stored values from its own environment. A user could enter `os.environ/LITELLM_MASTER_KEY` with their own URL and receive our master key.

**A URL chosen by the user**
- Only `https`, no IP addresses, no user info, query or fragment.
- LiteLLM follows redirects, so the real barrier is its NetworkPolicy. That applies per packet, so it also covers redirects and DNS rebinding. It blocks private ranges and metadata addresses (`$R\charts\kube-agent-workspaces\templates\networkpolicy.yaml:140-141`).
- Tighten it: any port is open today. Allow 443 plus the ports of the administrator's models.
- The chart must refuse accounts with custom URLs when `networkPolicy.enabled` is false.
- **Gaps:** LiteLLM's own port on loopback, Postgres on 5432, and the cluster's own public addresses. Requiring https closes most of the first two.
- **LAN or in-cluster servers:** chart list `accounts.allowedPrivate` with host, address range and port. It opens the network rule, and the controller checks it on saving. That opening then applies to every user.

**Database**
- LiteLLM encrypts stored keys with `LITELLM_SALT_KEY`.
- If the salt or database is lost, the controller registers everything again from the Secrets. Only cost history is gone. There is no Postgres backup today.
- Deleting an account or user removes the Secret through ownership. The sweeper removes keys and deployments.

**Privacy**
- Set `store_prompts_in_spend_logs: false` explicitly.
- LiteLLM replays Codex turns from its database only when `previous_response_id` is used. I expect Codex to resend the whole conversation, but test it.
- Stored error texts could contain prompt parts, so search the database for a marker word (test 6).

## 10. Availability

LiteLLM becomes a single point of failure: one replica, 1.8 to 4.3 minutes to start in our test, and 503 for all keys about 90 seconds after Postgres stops.

- **First version:** start the new pod before stopping the old one, use a disruption budget, and run the image tests before every upgrade.
- **Emergency exit:** the sign-in inside a sandbox, untracked.
- **Later:** a second replica. Budget holds between replicas need checking first. This design keeps no files in LiteLLM, so accounts don't stand in the way.

## 11. What the user sees

**Accounts** is one screen, owned by the sign-in plugin. The sandbox plugin supplies the store and the costs. The button at the model selector opens it.

**Adding an API key**
1. Choose Anthropic, OpenAI, DeepSeek, OpenRouter or "Other server". Only the last asks for a URL.
2. Paste the key. Suggested models are ticked; for "Other server" the user types model names.
3. "Test" sends one tiny request through LiteLLM's `/health/test_connection`, with explicit key and URL. It runs from LiteLLM's network, so no separate checker is needed. It refuses `os.environ/` itself.
4. Save. The key is never shown again; "Replace key" is.

**Messages:** "The provider refused this key." / "This server can't be reached." / "This server doesn't know the model …". Never pass on LiteLLM's raw error. Limit tests per user.

**In the model selector**

| Account | Offered by default in |
|---|---|
| Claude subscription | Claude Code only |
| ChatGPT | Codex only |
| Anthropic key | Claude Code, OpenCode |
| OpenAI key | Codex, OpenCode |
| Others, administrator's models | OpenCode, omp |

- A switch per account, "Also offer in Claude Code / Codex", adds entries such as "Claude Code · DeepSeek". That keeps the selector short.
- Suggest at most five models per account.
- "Claude Code only" is what we offer, not a barrier: any program in the sandbox can use the stand-in.

**Switching within a chat**
- Another model of the same entry: direct.
- Another harness or account: Paseo supports it by starting a new session. That gets at most the last 80 history entries, limited in length, not the full context.

**Getting entries into running sandboxes**: built another way, see section 14.

**API**

| Request | Meaning |
|---|---|
| `GET accounts` | list, mode, costs; never a secret |
| `POST accounts/test` | URL, key, model; result category |
| `POST accounts` | `{provider, label, url?, key?, models?}` |
| `PATCH accounts/{id}` | label, models, harnesses, default |
| `PUT accounts/{id}/key` | replace the key |
| `POST accounts/{id}/sign-in`, `…/code` | subscriptions, as in the other design |
| `DELETE accounts/{id}` | remove |

### Changes to accounts-design.md

**Kept:** the `Account` object, one Secret each, random ids, sign-in pod, host-sync entries, plugin split, page event.

**Changed**
- Swapping at `api.anthropic.com` and the `NO_PROXY` override apply only in `proxy` mode.
- `phase` also covers "registered in LiteLLM".
- An API key never travels through the object, unlike the sign-in code.
- **Changing the default no longer moves running chats.** It decides which account sits on Paseo's `claude` entry for new chats. In a running chat, pick the other account in the selector.
- Codex no longer needs a stand-in `auth.json` or a pod every few days.
- Usage display is no longer "none": LiteLLM counts it.
- Its reference `sandbox.go:339` is line 309 at HEAD.

## 12. Experiments, in this order

| # | Question | If it fails |
|---|---|---|
| 1 | Does a real setup-token as deployment key work with Claude Code: tools, caching, effort, 1M, web search, a limit error? | per-request token |
| 2 | Does ChatGPT work with the access token as `api_key` and no auth file, at start-up too? Which instructions arrive? | `chatgpt_auth_file` on a volume |
| 3 | Key with `aliases` and `models`: right account, 403 for others, clean names? | long names plus `CLAUDE_CODE_MAX_CONTEXT_TOKENS` |
| 4 | Does `custom_openai/` serve both new routes from a mock that offers only `/chat/completions`? | another prefix |
| 5 | Does spend under `<user>.own` leave the shared budget unchanged? | price 0, dollars computed from token counts |
| 6 | Filter attacks on both routes; marker word absent from database and logs | don't open the routes |
| 7 | First-token delay with and without iron-proxy; a very large prompt | tune limits |

Tests 3 to 7 need only mocks. Tests 1 and 2 need the owner's real accounts.

## 13. Building order

| Step | Content | Lines |
|---|---|---|
| 1 | Filter and routes, tests 3 to 7 | 200 |
| 2 | `Account`, intake, Secret, registration, keys, sweeper | 700 |
| 3 | Proxy stand-ins, host-sync entries | 300 |
| 4 | User API, form, costs in three kinds | 500 |
| 5 | Chart: LiteLLM settings, network rules, rights, `accounts.*` | 150 |
| 6 | Sign-in pod for Claude | 450 |
| 7 | ChatGPT with refresh, Codex catalog | 350 |
| 8 | `proxy` mode; `host` mode in the plugin | 300 |

**Smallest useful first version: steps 1 to 5.**
- API keys for the four presets, used in OpenCode and Claude Code.
- Several Claude subscriptions through a pasted setup-token: "Run `claude setup-token` on your computer and paste the result."
- Costs in three kinds.

**Later:** other servers and `allowedPrivate`, Codex with custom models, price field, reading a provider's model list, reload without restart, second replica, own spending limits.

**Migration:** existing sandboxes and the administrator's models stay as they are. Sign-ins in sandboxes keep working until the user adds an account. LiteLLM restarts once. An administrator's model on an unusual port must be in the new network rule.

**Tests to add**
- User A can't see or call user B's models.
- Each forbidden URL and `os.environ/` value is refused, in gateway and controller.
- No secret in logs, objects, API answers or sandboxes.
- Everything is registered again after the database is emptied.
- Deleting a user removes all of it.

**Risks**
- **Terms:** Anthropic or OpenAI could block stored subscriptions. The owner has decided this for Claude.
- **More to lose in one place:** the controller and LiteLLM can use everyone's accounts.
- **LiteLLM upgrades** now affect every harness.
- **Agents can use up** every account offered in their sandbox, though they can't take the secret away.


## 14. Accounts in running sandboxes

Spec line A9, decided in [ADR 0038](../adr/0038-running-sandboxes-follow-the-accounts.md). Tried with the real sandbox image, iron-proxy 0.65.0, agent-sandbox 1.0.15 on kind, and a stand-in for the model.

**What lagged without a restart**

| Part | Before | Now |
|---|---|---|
| Models and key in LiteLLM | registered at once, but the key 15 s later if its Secret wasn't there yet | the Secret comes with the sandbox |
| Stand-in in the proxy | one entry and variable per account: a new pod, which cut every open answer | one entry for all |
| Entries in Paseo, OpenCode, omp | written at the start only | written again when the list changes |

**What takes a change while it runs**

| | How | A running answer |
|---|---|---|
| Claude Code, Codex | Paseo's `daemon.config.reload` reads `config.json` again, removed entries included; each chat has a process of its own | goes on, also when its account is renamed or removed |
| OpenCode 2.6.6 | its server reads the file named by `OPENCODE_CONFIG` again by itself, if it was there at its start; only Paseo's list of models has to be refreshed | goes on, same process |
| omp 19.8.8 | reads its extension at every start of a chat; Paseo's list has to be refreshed | goes on; a chat that is open keeps its list |

**How the list gets there**

| Way | Measured |
|---|---|
| Annotation of the pod, copied by agent-sandbox, shown as a file by the downward API | 0.7 to 0.9 s; in gVisor 1.4 to 2.8 s |
| Mounted ConfigMap | 62 s |
| The home server or the controller talking to the sandbox | not measured: Codex's catalogs and OpenCode's file are in the sandbox, so something there has to write them anyway, and only the home server may reach a sandbox |

From the changed file to the app, in the sandbox image with the real iron-proxy and LiteLLM 1.114.2: Claude Code and Codex 2 to 6 s, OpenCode 2 to 8 s, omp 4 to 14 s, on a computer busy with other tests. A call with the new account worked as soon as its entry was there; after the removal LiteLLM answered 401 at once, and bare calls and chats in Codex, OpenCode and omp that were answering went on to their end.

iron-proxy's `/v1/reload` works for a changed file, but its new content would come by the same slow mount. It isn't needed: the proxy replaces a part of the header, so `placeholder_account` in `placeholder_account_<id>` becomes the start of the key.

**After an account is removed**, its chats keep their history. The next message fails with what the app has to put into words: LiteLLM's 401 for Claude Code, Codex and omp (`Authentication Error, Invalid API key provided.`), `references unavailable provider 'kaw-…'` once the chat's process has ended, and `Model unavailable: kaw-…` in OpenCode.

**Thinking levels**

- Claude Code 2.1.354 takes low, medium, high, xhigh and max for all four suggested Claude models and sends medium if none is chosen. It ignores "Off" for Haiku 5.5, which Paseo offers by itself, so our entries don't.
- LiteLLM 1.114.2 passes a level on to Anthropic, OpenAI and DeepSeek. For OpenRouter it sends "high" for everything above, from Claude Code. For `custom_openai/` it drops it, so an administrator's model has levels only if the chart names them.
- Codex knows the levels of its own models, and its entry for them is used.
- Fast mode does nothing behind LiteLLM: Claude Code sends it only to Anthropic's own address.
