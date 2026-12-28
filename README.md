# kube-agent-workspaces

Coding-agent workspaces on Kubernetes: Claude Code, Codex and open models behind one replaceable frontend, each in its own sandbox with its own identity.

**Status (2026-12-23): installed on the cluster, and workspaces are isolated from each other.** Sign-in through the gateway and cost tracking with LiteLLM are switched on; the first sign-in in a browser is still to come. See the [test results](docs/test-results.md) for what is proven and the [plan](docs/plan.md) for what comes next.

## Words

| Word | Means |
| --- | --- |
| **Sandbox** | ours: an isolated machine for your projects, with its own sign-ins, files and costs. In Kubernetes the resource is called `Workspace` |
| **Project** | Paseo's: a folder or repository in a sandbox |
| **Workspace** | Paseo's: one task in a project, listed under it |
| **Agent tab** | a chat with a coding agent in a Paseo workspace |
| **Terminal** | a shell in the sandbox |

## The recommendation

Run each harness whole, inside a gVisor pod managed by agent-sandbox, and use Paseo as the frontend. Users sign in through Authelia and own any number of sandboxes. Each sandbox has its own identity and its own proxy that holds its credentials.

| Layer | Choice | Still to build |
| --- | --- | --- |
| Frontend | [our fork of Paseo](https://github.com/lhns/paseo) with patches for sandboxes, one home server per user, our plugin to manage sandboxes | API keys in the plugin |
| Sign-in | Authelia, through a gateway | nothing |
| Harnesses | Claude Code and Codex on their subscriptions, OpenCode or omp for open models, chosen by test | choosing the open-model harness, ACP adapters |
| Sandbox | agent-sandbox with gVisor, long-lived pods, each with its own volume | nothing |
| Spawn API | a `Workspace` resource for UI, CLI and switchboard | nothing |
| Tool-call guard | callguard as a hook in every harness | release of the Codex adapter, callguard in the image |
| Secrets | subscription logins stay in the pod; everything else goes through one iron-proxy per sandbox | GitHub tokens |
| Control plane | switchboard, later, on top of the `Workspace` resource | later |

## Later: other frontends and one common interface

Paseo is the choice for now, not forever. Two alternatives are on the [roadmap](docs/roadmap.md) for another look:

- **[Apache Maka](docs/research/apache-maka.md)**: own agent, web UI, phone app and a directory of hosts. Today it runs Claude Code and Codex without their permission prompts.
- **[T3 Code](docs/research/frontends.md#t3-code-the-comparison)**: the largest community. It has no way to create sandboxes from the UI, and no official image.

Paseo, Maka and T3 Code each drive Claude Code and Codex in their own way. [ACP](docs/adr/0005-acp-as-the-exit-door.md) is the open standard that could replace this: one interface to every harness, and any frontend on top. It isn't the foundation yet, because it carries fewer features than the native interfaces and its network transport is a draft. The adapters aren't in the image yet either.

## Documents

| Document | Contents |
| --- | --- |
| [Spec](docs/spec.md) | what we want in Paseo; every change to the interface names its line |
| [Plan](docs/plan.md) | what gets built, the tests before it, the steps and their done criteria |
| [Design](docs/design.md) | requirements, architecture, risks, open questions |
| [Install](charts/kube-agent-workspaces/README.md) | the Helm chart and its settings; the values of an installation live with the cluster, not here |
| [User API](docs/user-api.md) | the gateway's API |
| [Decisions](docs/adr/README.md) | one ADR per decision |
| [Roadmap](docs/roadmap.md) | the tech tree: what is ready, blocked, done or dropped |
| [Test plan](docs/test-plan.md) | the tests that could prove the design wrong, with commands |
| [Test results](docs/test-results.md) | what was run on the cluster and what came out |
| [Test results: LiteLLM](docs/test-results-litellm.md) | cost counting, limits and what a key can reach |
| [Frontends](docs/research/frontends.md) | Paseo, T3 Code, OpenBitFun, OpenAgents and others |
| [Apache Maka](docs/research/apache-maka.md) | what it is, why not now, ideas to take over |
| [ACP, harnesses and subscriptions](docs/research/acp-and-harnesses.md) | adapters, billing rules, hooks, where callguard fits |
| [Sandboxes and spawning](docs/research/sandboxes-and-spawning.md) | agent-sandbox, in-pod servers, existing platforms |
| [gVisor and Codex](docs/research/gvisor-and-codex.md) | why Codex's sandbox failed, what is fixed, what is left to patch |
| [Secrets](docs/research/secrets.md) | OpenShell, iron-proxy and other injecting proxies |
| [Remote filesystem and shell](docs/research/remote-hands.md) | Mirage, AgentFS, Codex exec-server and others |
| [Protocols and standards](docs/research/standards.md) | which standards to adopt, watch or ignore |

## Evidence labels

- **[S]** read in source code, official documentation or an issue tracker
- **[C]** claimed by a project or a third party, not checked
- **[I]** inferred, not tested

Versions, star counts and issue states are as of 2026-12-22. These projects change weekly, so check again before relying on a detail.

## Roadmap upkeep

`docs/roadmap/nodes.yaml` is the source; `docs/roadmap.md` and the pages below `docs/roadmap/` are generated with the [tech-tree skill](https://github.com/lhns/design-skills/tree/main/skills/tech-tree). After each result or decision, edit the nodes, then run:

```sh
python <skill>/scripts/build.py --config tech-tree.yaml
python <skill>/scripts/check.py --config tech-tree.yaml
```
