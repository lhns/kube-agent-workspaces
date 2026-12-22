# Frontends

Requirements: Claude Code, Codex and open models in one UI, on Windows, connected to several machines or pods, with permissions, questions, subagents and resume.

## Comparison

| | Paseo | T3 Code | OpenBitFun |
| --- | --- | --- | --- |
| Repository | [getpaseo/paseo](https://github.com/getpaseo/paseo) | [pingdotgg/t3code](https://github.com/pingdotgg/t3code) | [openBitFun/OpenBitFun](https://github.com/openBitFun/OpenBitFun) |
| License | Apache-2.0 | MIT, trademarks excluded | MIT |
| Version | 0.22.2 (2026-12-21) | 0.1.17 (2026-12-19) | 2.0.0-preview (2026-12-17) |
| Stars | about 29k | about 108k | about 4.8k |
| Claude | Agent SDK with the `claude` binary | Agent SDK with the `claude` binary | `claude-agent-acp` |
| Codex | `codex app-server` | `codex app-server` | `codex-acp` |
| OpenCode | yes | yes, native 1.x and 2.x | `opencode acp` |
| Other ACP agents | yes | yes, by configuration | yes |
| Windows, web, phone | yes, yes, yes | yes, yes, yes | yes; web and phone need their account ([C]) |
| Many hosts in one client | yes | yes | SSH, Docker, WSL |
| Official container image | yes | no | no |
| API | TypeScript SDK, CLI, MCP | CLI, MCP; no stable SDK | no usable public SDK |
| Kubernetes support | none built in | none built in | none |

## Paseo: first choice

For ([S]):

- The official image runs headless, serves the web UI and needs only `PASEO_PASSWORD`. It runs as uid 1000 without root, and its docs show how to add the harness CLIs.
- `@getpaseo/client` is documented as the supported API and can create agents, send prompts and wait for results.
- Hosts can be linked, so an agent on one can start agents on another and see them as subagents.
- Claude loads user, project and local settings, so `CLAUDE.md`, hooks and skills should load.
- Claude's questions are handled.
- `paseo import` takes over an existing native session by its ID.
- Plugins can add providers. A self-hosted relay is available.

Against:

- One person has about 6,000 commits; the next human contributor has 36. Pull requests are closed by default ([S]).
- Its generic ACP client pins an old ACP SDK, and no handling of questions was found there. That affects extra ACP agents, not Claude or Codex ([S]).
- An open issue reports the desktop app stuck on "Reconnecting" over a LAN connection (#10876).
- Resuming a Paseo session in the native CLI is expected but not checked.

## T3 Code: the comparison

For ([S]):

- The largest community, and a generic ACP provider that accepts any local ACP command.
- One client connects to many servers. `t3 serve` runs headless.
- Threads are native Claude and Codex sessions. It can import from the Claude, Codex and Pi CLIs.
- MCP tools and a CLI can start threads and send prompts.

Against:

- No official image. A server in a pod needs a pairing command run inside the pod; `T3CODE_AUTH_TOKEN_FILE` exists only in a fork.
- Creating machines on demand is an open request (#47266). Contributions for providers and connection methods are closed automatically.
- The maintainers don't promise a stable public SDK (#10929).
- It sets `CLAUDE_CODE_ENTRYPOINT=t3-code`, which open reports connect to differences from the native CLI.
- Pending approvals don't survive a restart.
- Open Windows bugs include Codex's MCP startup (#48116) and the server aborting at start (#62085).
- New threads default to full access ([C]).

## OpenBitFun: runner-up

It drives all harnesses over ACP and starts them on the target machine through SSH or `docker exec`. The idea of launching a harness over a plain input/output stream would carry over to `kubectl exec`.

Against: a preview release after a UI rewrite, open reports about Codex session creation (#3343) and Claude model switching (#4117), adapters installed unpinned through `npx`, and no question handling found.

## OpenAgents: skip

[OpenAgentsInc/openagents](https://github.com/OpenAgentsInc/openagents) changed its license from Apache-2.0 to "MIT + NO CLAUDE" on 2026-12-19. The license excludes Anthropic and its systems, and the repository's `AGENTS.md` tells Claude agents to leave. **Don't point Claude at it or copy its code.**

Apart from that, its main product is now its own terminal agent, and the latest 300 commits come from one account.

## Others

| Project | Note |
| --- | --- |
| Zed | the most complete ACP client seen; an editor, no web or mobile client found |
| Mjolnir | web UI and HTTP API, SSH and containers; GPL-3.0, small |
| acp-ui | direct ACP over WebSocket; idle since May |
| Happy, OpenChamber, Harnss | seen, not examined |
| Terminal ACP clients | cconnect-acp, micro-acp, acptui, acpc and Toad, from the earlier notes; not checked again |
