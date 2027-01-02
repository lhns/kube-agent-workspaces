# Layers: what is tied to what, and how interfaces become swappable

2 January 2027. Our own code was counted; other projects were read, not tried.

## In short

- The harnesses are not what ties us. Paseo and T3 talk to Claude Code and Codex themselves; we only give them accounts and settings. What ties us is how deep our pages sit in Paseo.
- The layer for interfaces exists: the [user API](../user-api.md). Rule from now on: everything about users, sandboxes, projects, accounts and setup is behind it, and an interface only shows it.
- ACP could become the layer below the interfaces. It is worth a small trial, not a rebuild yet.

## The layers

| | Layer | Today | Tied to |
|---|---|---|---|
| 1 | Where a sandbox runs | agent-sandbox, a runtime class per profile | little: only the controller knows it |
| 2 | Platform: users, sandboxes, projects, accounts, setup, costs | `Workspace`, `User`, controller, user API | Paseo in seven Go files: names of variables, home servers, page policy |
| 3 | Inside the sandbox: helper for projects, accounts, setup | port 3775, same for both interfaces | little |
| 4 | Agents with their accounts | written once for each interface: `image/litellm-setup.js` (256 lines) and `second-ui/box/setup.js` (268) | agent and interface, each with each |
| 5 | Interfaces | Paseo: 31 patches (11,300 lines with context) and a plugin (7,400). T3: replacements and pages (3,400) | fully, and heavily in Paseo |

How modular it is can be measured: adding T3 (pull requests 28, 32 and 33, without tests) took 4,900 lines in its own folder and about 1,200 outside. Projects as a job of the platform (30) took another 1,600, and would have been needed for any second interface.

## ACP

| [Condition of ADR 0005](../adr/0005-acp-as-the-exit-door.md) | On 2 January 2027 |
|---|---|
| v2 and network transport stable, nothing lost when a connection drops | No: v2 is in preview since 20 November, the network transport a proposal without replay. Only needed if an interface is to reach a sandbox by ACP itself; inside the sandbox an agent is started as a program |
| Questions, subagents, resuming as natively | The adapters for Claude and Codex say so for most of it. Not tried |
| Subscriptions | Nothing changes: the adapter for Claude uses the Agent SDK, as Paseo does. The owner has decided this for their installation ([accounts](accounts.md)) |
| An interface we use speaks ACP to remote harnesses | No. Both speak it to programs beside them: Paseo to any ACP agent, T3 to certain ones, Claude and Codex not among them |

**Extending ACP** is possible: names beginning with `_` are free for own use, and a proxy can stand between interface and agent. It can choose an account, an address or add instructions. It can't add a button to an interface that doesn't know the extension. ACP covers chats; sandboxes, projects, files, diffs, terminals and sign-in are not in it.

**What would be lost today**, from the documents, source and open issues of the adapters (claude-agent-acp 0.120, codex-acp 2.18), not tried:

| | ACP 2 | Adapters | Paseo 0.23 as a client |
|---|---|---|---|
| Chat, tools, permissions, questions, models, effort, resuming | final or in the v2 preview | there | there |
| Subagents | final | both | nothing found for it |
| A message into a running turn | no method of its own | Codex by an extension; Claude not in v2 ([#1498](https://github.com/agentclientprotocol/claude-agent-acp/issues/1498)) | has it in its plugin adapter |
| Editing an earlier message | draft | both, in v2 | off for ACP agents |
| Setting files back too | not in it | Codex: files stay; Claude: only the chat is described | Claude natively only |
| Limits of the subscription | draft | both | nothing found for it |
| Instructions of the client | final | both by the protocol | off for ACP agents |
| Codex without its own sandbox | | its modes outrank `config.toml` ([#310](https://github.com/agentclientprotocol/codex-acp/issues/310)) | |

Paseo's ACP library is 0.17.1, which speaks version 1; the adapters use 2.16. So the larger part of the work would be an ACP 2 client in the Paseo fork, and the same again in T3.

**To gain:** layer 4 once instead of per interface, and new ACP interfaces with little work. **To lose:** whatever an adapter doesn't carry, and one more part between us and each release of an agent.

**The trial:** Claude and Codex through `claude-agent-acp` and `codex-acp` in Paseo, against the native way, with `test/harness-requests`. To pass: questions, subagents, resuming after a restart, thinking levels, auto mode, web search, changing the account in a chat. For T3, whether an own ACP agent can be added without patching. If either fails, layer 4 becomes one description of agents and accounts with a small writer per interface, which is worth doing anyway.

## Others

| | What it is | For us |
|---|---|---|
| [kagent](kagent.md) | a product with its own interface | better at: idle agents that wake in under a second (with Substrate), agents as Kubernetes resources, agents calling each other. Missing: subscriptions, several projects in a sandbox, terminals, files, diffs, our interfaces |
| [Sandbox Agent](https://github.com/rivet-dev/agents) | a server in the sandbox with one API for Claude Code, Codex, OpenCode and others, without an interface | the nearest to a layer over harnesses. It would replace the servers of Paseo and T3, so both would have to be rewritten for it |
| [AstraBox](https://github.com/Colton-z/AstraBox) | a self-hosted product like Claude Managed Agents, version 0.1, three months old, one developer | see below |
| coder/agentapi | HTTP over the agents' terminals | archived |

None is a layer that Paseo or T3 could sit on.

### AstraBox

Documents of 0.1.23 read on 2 January 2027, not installed. The nearest to our platform as a whole, made for teams that give tasks to prepared agents.

| | AstraBox | Ours |
|---|---|---|
| Parts that can be swapped | agents, sandboxes, models, sign-in, storage: each an interface with its own test suite | one API, the rest grown |
| Chats | kept in a database, go on in a new sandbox | kept on the sandbox's disk |
| Starts | prepared sandboxes, in seconds by its account | about a minute for a new one under Kata |
| ChatGPT subscription | several accounts per user | not yet |
| Claude subscription | signed in again inside each conversation's sandbox, never stored | stored once for all sandboxes ([accounts](accounts.md)) |
| Git | one GitHub repository per agent, with a key that an administrator sets up | any server, the user's own accounts, several projects in a sandbox |
| Files without a storage volume | gone with the sandbox; idle ones are ended on Kubernetes | always kept |
| Interface | its own, in the browser; a second one would have to be written for its API | Paseo and T3, later Paseo's app |
| Kubernetes | sandboxes in the cluster, the service itself by Compose; agent-sandbox possible, but not the tested way | everything, by chart and Flux |

**On Kubernetes** it uses [OpenSandbox](https://github.com/opensandbox-group/OpenSandbox) 1.2.1 (Apache-2.0): its own resources `BatchSandbox` and `Pool`, or agent-sandbox untested. OpenSandbox also has Fast Sandbox, Firecracker machines that are saved with their memory and wake on access; volumes there are experimental.

**Secrets** are encrypted in its database. An outbound proxy beside the agent, in the same pod, puts them into matching requests; the agent sees placeholders. This doesn't work with gVisor, nor with OpenSandbox's pools unless the pool has the proxy already. Ours does the same from a pod of its own. Under Kata all containers of a pod share one virtual machine, so a proxy in the agent's pod would be behind a weaker wall than ours.

**Worth taking** (both Apache-2.0):

1. ChatGPT accounts by OpenAI's own way, [Sign in with ChatGPT](https://developers.openai.com/siwc/token-sharing-open-source), which is for open-source apps that users host themselves. It is a preview. The sign-in returns to `127.0.0.1`, so it ends on the user's computer, not on our page. Codex gets a plain API address and a key, which our proxy or LiteLLM can fill in and renew. AstraBox: `astrabox/providers/model_chatgpt_plan.py`. This replaces the plan with Codex's own sign-in in [accounts-and-models.md](accounts-and-models.md#7-chatgpt), if a trial works; web search and a hosted platform's status under OpenAI's terms are to be checked.
2. Opening TLS only for addresses that have a secret, and passing everything else through untouched. iron-proxy opens all or nothing ([0010](../adr/0010-iron-proxy-for-other-secrets.md)).
3. One interface per agent with a test suite that every agent has to pass.

Not worth taking: OpenSandbox in place of agent-sandbox. It would replace what works, and its quick starts don't go with our disks yet.

## Steps

1. One Paseo server with its own sign-in ([0047](../adr/0047-one-paseo-server-with-its-own-sign-in.md)): its backend only passes requests on to the user API, with the user's own sign-in.
2. With Paseo 0.23: each patch that its plugins can replace goes.
3. The ACP trial.
4. Layer 4 in one place, by ACP or by one description.
