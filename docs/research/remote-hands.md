# Remote filesystem and shell

The idea: the harness, with its login, stays in one place, and its file edits and commands happen on another machine. Several projects do parts of this.

## Projects you may have heard of

| Project | What it is | With the real Claude Code or Codex |
| --- | --- | --- |
| [Mirage / AgentVFS](https://github.com/strukto-ai/mirage) | virtual filesystem and shell, with SSH and Docker machines; experimental | Codex through its environments file, Claude through MCP or a replaced shell ([C]) |
| [AgentFS](https://github.com/tursodatabase/agentfs) | agent filesystem in SQLite, mountable; beta | storage only, no remote commands |
| [just-bash](https://github.com/vercel-labs/just-bash) | simulated shell with an in-memory filesystem | no |
| [Flue](https://github.com/withastro/flue) | agent framework with swappable sandboxes | no, own agent |
| [Pydantic AI](https://github.com/pydantic/pydantic-ai) workspaces | SSH and agent-sandbox backends | no, own agent |
| [deepagents](https://github.com/langchain-ai/deepagents) backends | pluggable file and command backends | no, own agent |
| [Pi](https://github.com/earendil-works/pi) | tool operations can be redirected; an SSH example is included | Pi only |
| Codex exec-server | Codex's own remote execution; experimental | Codex only |

Frameworks that run their own agent can't use the Claude or ChatGPT subscriptions this way, because those need the vendors' harnesses.

## By harness

### Codex

`codex exec-server` serves processes and files over WebSocket or stdio. `CODEX_HOME/environments.toml` defines where commands run, by URL or by starting a program ([S]). An untested idea that follows from this:

```toml
default = "sandbox"
include_local = false

[[environments]]
id = "sandbox"
program = "kubectl"
args = ["exec", "-i", "POD", "--", "codex", "exec-server", "--listen", "stdio"]
```

Codex and its login would stay outside while the pod does the work. The layout matches Codex's own test for an `ssh` environment, with `kubectl` put in its place.

### Claude Code

No equivalent was found. The options are:

- Disable the built-in tools and replace them through MCP. [cc-remote](https://github.com/AkaraChen/cc-remote) is the best reference, though it works in the other direction. farhand, claude-ssh-remote and remote-claude are very small projects.
- `CLAUDE_CODE_SHELL_PREFIX` wraps shell commands, but also hooks and the startup of MCP servers. File edits stay local.
- Self-hosted sandboxes for Anthropic's Managed Agents need an API key.

### OpenCode

It has paired machines behind an experimental flag.

### Without help from the harness

sshfs and mutagen move files, but commands still run locally. No working project was found that redirects an unmodified harness's system calls to another machine.

### ACP

v1 has client-side file and terminal methods, but none of the three harness adapters use them, and v2 removes them ([S]).

## When it's worth it

Remote access wins when:

- the sandbox runs untrusted code and must never hold a login,
- the target can't run a harness, or
- one session has to span several machines or outlive its sandbox.

Running the whole harness in the sandbox wins otherwise. It behaves the same for every harness, avoids a round trip per tool call, and keeps hooks and local MCP servers with the code. With remote access, anything not redirected runs on the machine that holds the credentials.

The first thing to try would be Codex with `kubectl exec`, after the [test plan](../test-plan.md).
