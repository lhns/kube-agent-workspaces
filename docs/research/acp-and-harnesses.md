# ACP, harnesses and subscriptions

## 1. Corrections to the earlier notes

The notes "Agent-agnostic coding setup with ACP" need these corrections ([S]):

- **There is no separate Agent SDK credit.** The change announced for June 2026 was paused on 15 June.
- **Claude's questions work over ACP v1** if the client supports elicitation. Subagents on v1 need a client capability.
- **The Claude adapter negotiates ACP v2 by itself.** `CLAUDE_AGENT_ACP_EXPERIMENTAL_V2` no longer exists. `CLAUDE_AGENT_ACP_PROTOCOL` can restrict the version.
- **Dates:** elicitation became stable on 22 July. Subagents became stable, and v2 reached Preview, on 20 November.

Not checked again: the enforcement timeline from January to April 2026, and the claims about Pi.

## 2. Subscriptions

### Claude

Billing, from Anthropic's [support article](https://support.claude.com/en/articles/15036540-use-the-claude-agent-sdk-with-your-claude-plan): "when you're signed in with your Claude plan, the Claude Agent SDK and claude -p still draw from your subscription limits." The article says "for now", so this can change.

Separate [monthly API credits](https://support.claude.com/en/articles/17154008-monthly-api-credits-for-max-ultra-and-team-plans) exist for Max, Ultra and Team plans. They must be claimed, need an API key, and don't cover interactive Claude Code.

Policy, from the [legal page](https://code.claude.com/docs/en/legal-and-compliance):

- Allowed: signing in to the unmodified Claude Code binary with your own subscription, also where a platform hosts Claude Code.
- Not allowed: third-party developers offering Claude.ai login, or routing requests through plan credentials on behalf of their users. Developers also may not collect, store or intermediate those credentials.
- Plan limits assume ordinary, individual use.

Reading for this setup: a personal frontend that runs the real binary under your own login looks fine. Offering it to other people under your login does not. Tools built on the Agent SDK are less clear-cut, because developers building products are told to use API keys. This is an interpretation, not legal advice.

### Codex

- Usage follows the ChatGPT plan when signed in with Codex's own login ([S]).
- OpenAI's docs invite deep integration through the app server. No ban like Anthropic's was found, though the terms weren't reviewed in full.
- One `auth.json` must not be shared between machines or parallel jobs. Log in separately per sandbox with `codex login --device-auth`.

### Open models

Use a harness made for them; see [section 5](#5-harnesses-for-open-models). Codex accepts only the Responses API. Anthropic doesn't support pointing Claude Code at other companies' models.

## 3. ACP

[ACP](https://agentclientprotocol.com) is a JSON-RPC protocol between a client (UI) and an agent (harness).

- v1 is stable and v2 is in Preview.
- Only stdio is standardised. HTTP and WebSocket are a draft, without replay of in-flight messages.
- v2 removes the client-side file and terminal methods.

| | claude-agent-acp 0.119.0 | codex-acp 2.16.2 | opencode acp 2.6.6 |
| --- | --- | --- | --- |
| ACP versions | v1, v2 | v1, v2 | v1 |
| Permissions, questions | yes | yes | yes |
| Subagents | child sessions | child sessions | merged into the parent |
| Load, resume, fork | yes | yes | yes |
| User settings and hooks | loaded | loaded; hooks must be trusted | own configuration |
| Native transcripts | shared with the CLI | shared with the CLI | stored by OpenCode |

The Claude adapter skips the workspace trust dialog, so hooks in a repository run without asking.

What gets lost compared with the native interfaces: Claude's in-process SDK hooks and free SDK options; Codex's file, process and dynamic tool calls; OpenCode's shared server. Several richer features exist only as vendor extensions.

## 4. Where callguard fits

### Hook or ACP proxy

callguard could run as a proxy between client and agent, for example `callguard acp -- codex-acp` (a made-up command). It would answer permission requests itself, forward only `ask`, and get the judge's context from the stream.

It can only decide calls the harness asks about:

| Harness | Can it ask about every call? |
| --- | --- |
| Claude Code | documented with an `ask` rule for `*`, untested |
| Codex | no; commands its sandbox permits never ask |
| OpenCode | with a catch-all `ask` rule, which agent rules can override |

So hooks are the main route. The proxy stays an optional extra for ACP clients.

### Codex adapter

Facts from the Codex source at `d38f09a` ([S]):

- `PreToolUse` covers the shell, `apply_patch`, MCP and most local tools, but not hosted web search.
- `ask` is not supported in `PreToolUse`. The output counts as invalid, and by default the command then runs.
- `onFailure: block` stops the call when the hook fails. It needs a synchronous hook.
- `PermissionRequest` can allow or deny, but only fires when Codex already wants approval.
- Hooks can be defined by the administrator in `/etc/codex/requirements.toml`. `allow_managed_hooks_only` ignores all others.

Mapping:

| callguard | `PreToolUse` | `PermissionRequest` |
| --- | --- | --- |
| `allow` | no output, the normal flow continues | allow |
| `ask` | **deny**, with a reason | no decision, so the person is asked |
| `deny` | deny, with a reason | deny |

Denying on `ask` is strict: the person can't approve such a call from the hook. Codex's own approval flow only covers calls it wants to ask about.

Sketch of the managed configuration. The keys appear in Codex's own tests, but the file as a whole hasn't been run:

```toml
# /etc/codex/requirements.toml, root-owned
allow_managed_hooks_only = true

[hooks]
managed_dir = "/usr/local/lib/callguard"

[[hooks.PreToolUse]]
matcher = "*"

[[hooks.PreToolUse.hooks]]
type = "command"
command = "/usr/local/lib/callguard/callguard hook codex --policy /etc/callguard/policy.json"
timeout = 15
onFailure = "block"
```

`callguard hook codex` is in an open pull request. OpenAI itself calls hooks an incomplete enforcement boundary, so the pod stays the real limit.

### In the pod

The agent and its harness run as the same user, so anything that user can write, the agent can change. The policy, the callguard binary, Claude's managed settings and Codex's `requirements.toml` therefore belong in the image, owned by root. OpenCode has no confirmed equivalent (switchboard tracks this as Q250), so its plugin counts as advisory.

## 5. Harnesses for open models

Claude and ChatGPT subscriptions stay with Claude Code and Codex. This is only about the third harness, for open models.

| | [OpenCode](https://github.com/anomalyco/opencode) | [Pi](https://github.com/earendil-works/pi) | [Oh My Pi (omp)](https://github.com/can1357/oh-my-pi) |
| --- | --- | --- | --- |
| Idea | complete harness | minimal core you extend | Pi with everything built in |
| License, stars | MIT, about 235k | MIT, about 128k | MIT, about 42k |
| Permissions | allow, ask or deny, with patterns | none, by design | approval modes plus rules per tool; default is full access |
| Questions | yes | no | yes |
| Subagents, plan mode | yes | no | yes |
| `/goal` | built in; a separate review decides when it's done | not built in | built in; the agent decides; optional token budget |
| ACP | yes, v1 | no | yes |
| LiteLLM and local models | yes | yes | yes, listed by name |
| Reads other tools' configuration | some | `AGENTS.md`, `CLAUDE.md` | `CLAUDE.md`, `.claude`, Codex and OpenCode files |
| Paseo | built in, on | built in, on, no permission modes | built in, off by default |
| callguard | plugin, untested | extension, untested | none; the Pi extension may work ([I]) |

- **Pi** would mean building permissions, questions and subagents ourselves, which is what this project tries to avoid. It's the better choice for someone who wants to design their own harness.
- **omp** matches the requirements at least as well as OpenCode on paper. It exposes Pi's `tool_call` hook, which can block a call before it runs.
- **OpenCode** has the largest community, finer permission rules and support in more frontends, so more people would run into its bugs first. None of that shows it's the better harness; [ADR 0011](../adr/0011-choose-the-open-model-harness-by-test.md) leaves the choice to a test.

The feature rows come from the projects' own documentation ([S]). None of them was run.
