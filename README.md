# kube-agent-workspaces

Coding-agent workspaces on Kubernetes: Claude Code, Codex and open models behind one replaceable frontend, each in its own sandbox with its own identity.

**Status (2026-12-22): the controller and CLI work on a local test cluster; the rest is designed.** The main path works on the cluster; see the [test results](docs/test-results.md) for what is proven and the [plan](docs/plan.md) for what comes next.

## The recommendation

Run each harness whole, inside a gVisor pod managed by agent-sandbox, and use Paseo as the frontend. Users sign in through Authelia and own any number of sandboxes. Each sandbox has its own identity and its own proxy that holds its credentials.

| Layer | Choice | To build |
| --- | --- | --- |
| Frontend | Paseo unmodified, one home server per user; T3 Code only if that fails | a small plugin |
| Sign-in | Authelia, through a gateway | gateway, copied from kube-webtop-workspaces |
| Harnesses | Claude Code and Codex on their subscriptions, OpenCode or omp for open models, chosen by test | one container image |
| Sandbox | agent-sandbox with gVisor, long-lived pods, each with its own volume | nothing |
| Spawn API | a `Workspace` resource for UI, CLI and switchboard | controller, CLI, Helm chart |
| Tool-call guard | callguard as a hook in every harness | a Codex adapter |
| Secrets | subscription logins stay in the pod; everything else goes through one iron-proxy per sandbox | proxy configuration |
| Control plane | switchboard, later, on top of the `Workspace` resource | later |

ACP is the way out, not the foundation: the image also carries the ACP adapters, so another client can replace the frontend.

## Documents

| Document | Contents |
| --- | --- |
| [Plan](docs/plan.md) | what gets built, the tests before it, the steps and their done criteria |
| [Design](docs/design.md) | requirements, architecture, risks, open questions |
| [Decisions](docs/adr/README.md) | one ADR per decision |
| [Roadmap](docs/roadmap.md) | the tech tree: what is ready, blocked, done or dropped |
| [Test plan](docs/test-plan.md) | the tests that could prove the design wrong, with commands |
| [Test results](docs/test-results.md) | what was run on the cluster and what came out |
| [Frontends](docs/research/frontends.md) | Paseo, T3 Code, OpenBitFun, OpenAgents and others |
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
