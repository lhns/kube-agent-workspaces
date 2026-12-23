# Protocols and standards

Judged by whether Claude Code, Codex and OpenCode support them. A standard none of them uses doesn't make the setup more portable.

## Use now

| Standard | Purpose | Support |
| --- | --- | --- |
| [ACP](https://agentclientprotocol.com) | client to harness | adapters for Claude Code and Codex, built into OpenCode; not used here yet ([ADR 0005](../adr/0005-acp-as-the-exit-door.md)) |
| [AGENTS.md](https://agents.md) | shared instructions | Codex and OpenCode natively; Claude Code since 2.1.277, by default only if the project has no `CLAUDE.md` |
| [Agent Skills](https://agentskills.io) | shared skills | all three, in different folders |
| [MCP](https://modelcontextprotocol.io/specification/2026-07-28/changelog) | tools | all three, with gaps in newer features |
| [Open Responses](https://www.openresponses.org) | model API | the only format Codex accepts; OpenCode supports it |
| [OpenTelemetry GenAI](https://github.com/open-telemetry/semantic-conventions-genai) | usage data | all three send some of it; names still change |

Skill folders: Claude Code documents `.claude/skills`, Codex reads `.agents/skills`, and OpenCode reads both. Keep one source and link or copy it.

No shared format was found for subagent definitions or MCP server configuration. Those have to be generated per harness.

## Watch

| Standard | Why wait |
| --- | --- |
| [Agent Plugins 1.1](https://agent-plugins.org/specification) | portable pre-tool hooks, published this month. Codex accepts only 1.0, OpenCode declined, Claude Code has an open request. No `ask`, and a crashed hook gives no decision |
| [A2A](https://github.com/a2aproject/A2A) | agent to agent; none of the three supports it. Possibly useful at switchboard's edge |
| [OpenSandbox](https://github.com/opensandbox-group/OpenSandbox) API | could become a common sandbox API; its lifecycle spec is at 0.1.0 |
| [Docker Sandbox Kit](https://github.com/docker/sandbox-kit-spec) | an image that declares its credentials and allowed hosts; experimental |
| [ATIF](https://github.com/harbor-framework/atif) | transcript exchange format; no native output from any of the three, and not made for resuming |
| [AuthZEN](https://openid.net/specs/authorization-api-1_0-final.html) | only if callguard ever asks an external policy engine |
| SPIFFE and workload identity | for API and organisation logins, not subscriptions |

## Ignore for this setup

- **AG-UI, A2UI, MCP Apps:** aimed at building web apps around agents.
- **IBM's ACP:** a different protocol with the same name, merged into A2A.
- **AGNTCY SLIM, ID-JAG, WIMSE, Agent Trace, AARM:** no benefit found here.
- **Cedar:** a policy language, at most an engine inside callguard.

## Two conclusions

**MCP isn't a remote shell layer.** Tools for files and commands can be offered through it, but there is no standard interface for them, and none of the three harnesses is known to redirect its *built-in* tools through MCP by itself.

**callguard should keep a neutral core with one adapter per harness.** The tool categories in Agent Plugins (shell, file, web, MCP) are a good model for its input, and an adapter can follow once a harness supports the standard.
