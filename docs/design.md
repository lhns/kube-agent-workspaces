# Design

Status: mostly built, 2026-12-23. Several decisions are still [proposed](adr/README.md). The [test results](test-results.md) show what has been tried on the cluster. Evidence labels are explained in the [README](../README.md#evidence-labels).

## 1. Goal

Every layer of the coding setup should be replaceable, so that no single vendor's tool is a dependency.

Requirements:

1. One frontend for Claude Code, Codex and open models.
2. Claude and ChatGPT subscriptions keep working, which means running the vendors' real harnesses.
3. Sessions run locally on Windows or in the existing agent-sandbox.
4. An API can spawn a sandbox with a harness inside.
5. callguard fills in the permission features that Claude Code provides today.
6. Secrets stay away from the agent where possible, for example through an injecting proxy.
7. Optionally, a harness can work on the files and shell of another machine.
8. switchboard can later sit on top.
9. Several users sign in through Authelia, and each can own several sandboxes.
10. Each sandbox has its own identity, and that alone decides what its agent can reach, including SSH and other systems.

## 2. What already exists

| Piece | State |
| --- | --- |
| agent-sandbox | v1.0.15 in k0s-flux, with the extensions, API `v1beta1` ([S]) |
| gVisor | `release-20261207.4` plus PR 17815, built by us, on all workers ([results](test-results.md#test-a-harnesses-in-gvisor)) |
| Sandbox namespace | `sandboxes`: egress to DNS and the public internet only, ingress denied by default, `emptyDir` workspaces, no PVCs in templates (ADR 0082) ([S]) |
| callguard | adapters for Claude Code, Hermes, opencode 2.x and pi; only Claude Code verified in real sessions; the Codex adapter is an open pull request ([S]) |
| switchboard | phase 1 built, with its own harness `Adapter` interface; an injecting egress gate (`sb-gate`) is planned ([S]) |
| agent-workspace | container images for claude, opencode, pi, cline and hermes; no Codex image ([S]) |

Two consequences:

- Pods in `sandboxes` cannot reach in-cluster services, so a secret proxy or LiteLLM needs a separate namespace with its own egress policy. ADR 0082 already asks for that when a consumer needs the cluster or a volume.
- switchboard's requirement SB-SCOPE-12 rejects agent-sandbox as "alpha". It now serves `v1beta1`, so that reason deserves another look.

## 3. Architecture

The [plan](plan.md#what-gets-built) has the diagram, the list of parts and the security rules. Paseo, agent-sandbox and iron-proxy are used as they are and can be swapped.

### Image contract

The image has a **session server slot**: nothing about a workspace depends on Paseo outside the image. The home server does.

- One non-root server process as the entrypoint, listening on one port.
- Claude Code, Codex and the open-model harness installed at pinned versions.
- OpenCode and omp have ACP built in. The adapters `claude-agent-acp` and `codex-acp` are not in the image yet.
- `/home/<user>` on the volume, holding logins, native sessions and server state.
- Codex set to `workspace-write` with network; Paseo's relay and speech models off.
- What package managers need without root, and a system-wide note to every harness about the sandbox's limits ([ADR 0029](adr/0029-sandboxes-install-packages.md)).
- Not there yet: callguard, its policy and the managed hook configuration, owned by root and not writable by the agent.

### Model costs

Optional and off by default ([ADR 0018](adr/0018-litellm-for-paid-models.md), values in the [chart](../charts/kube-agent-workspaces/README.md#model-costs)). The chart brings LiteLLM and Postgres. Claude and ChatGPT subscriptions don't go through them.

- The controller makes each workspace's key, stores it in the Secret `<workspace>-llm` and then registers it, with the owner as LiteLLM user and no team. Only the workspace's proxy that opens TLS gets it; the sandbox sees `placeholder-litellm`.
- Budgets are `spec.budget` of the Workspace (total) and of the User (per month), or the chart's defaults. `status.cost` and the condition `ModelsReady` show the result. A LiteLLM that is down never keeps a workspace from starting.
- The key may call chat completions, `/v1/messages` (with `count_tokens`), `/v1/responses` and list models, so Claude Code and Codex can use the same models. A filter in LiteLLM (`kaw_filter.py`) lets only known request fields through, per route, and refuses tools that run at a server (but Claude Code's web search with a user's own Anthropic account, [ADR 0037](adr/0037-anthropic-accounts-get-all-of-claude-code.md)), stored files and responses, content by address and everything else under these routes. Codex needs `web_search = "disabled"`.
- Network: the proxy's blocked address ranges leave out LiteLLM's Service address and nothing else; NetworkPolicies and kube-vnet let only proxies and the controller reach LiteLLM, and only LiteLLM reach Postgres.
- Keys of deleted workspaces are swept up every minute.

### Spawn contract

| Operation | Meaning |
| --- | --- |
| `create` | profile, repository, volume size, grants; the server sets the owner |
| `list` | the caller's own sandboxes with state and profile |
| `stop` / `start` | the pod goes away, the volume stays |
| `connect` | not built: opens the sandbox in the owner's home server; the CLI needs a relay, because port-forwarding doesn't reach into gVisor pods |
| `delete` | deletes the sandbox, its proxy and its identity; the volume stays until its user deletes it ([ADR 0020](adr/0020-the-gateway-asks-the-controller-deletes-disks.md)) |

Two fields stay separate from the start, even though both point at the pod in version 1: **where the harness runs** and **where the workspace is**. That leaves room for [remote filesystem and shell access](research/remote-hands.md).

## 4. Decisions

The reasons and alternatives are in the ADRs.

| ADR | Decision | Status |
| --- | --- | --- |
| [0001](adr/0001-run-the-whole-harness-in-the-sandbox.md) | Run the whole harness in the sandbox | Proposed |
| [0002](adr/0002-long-lived-workspaces-first.md) | Long-lived workspaces first | Proposed |
| [0003](adr/0003-one-session-server-per-pod.md) | One session server per pod | Proposed |
| [0004](adr/0004-paseo-as-the-first-frontend.md) | Paseo as the first frontend | Proposed |
| [0005](adr/0005-acp-as-the-exit-door.md) | ACP as the exit door | Proposed |
| [0006](adr/0006-keep-gvisor.md) | Keep gVisor | Proposed |
| [0007](adr/0007-a-workspace-resource-and-controller.md) | A `Workspace` resource and its controller | Accepted |
| [0008](adr/0008-callguard-in-the-harness-hooks.md) | callguard in the harness hooks | Proposed |
| [0009](adr/0009-subscription-logins-stay-in-the-pod.md) | Subscription logins stay in the pod | Proposed |
| [0010](adr/0010-iron-proxy-for-other-secrets.md) | iron-proxy for all other secrets | Accepted |
| [0011](adr/0011-choose-the-open-model-harness-by-test.md) | Choose the open-model harness by test | Proposed |
| [0012](adr/0012-a-helm-chart-for-the-static-part.md) | A Helm chart for the static part | Accepted |
| [0013](adr/0013-users-from-authelia-sandboxes-owned-by-users.md) | Users come from Authelia and own sandboxes | Proposed |
| [0014](adr/0014-one-identity-and-proxy-per-sandbox.md) | One identity and one proxy per sandbox | Accepted |
| [0015](adr/0015-ssh-with-short-lived-certificates.md) | SSH with short-lived certificates | Proposed |
| [0016](adr/0016-shape-of-the-workspace-resource.md) | Shape of the `Workspace` resource | Accepted |
| [0017](adr/0017-one-front-door-and-one-api.md) | One front door and one API | Accepted |
| [0018](adr/0018-litellm-for-paid-models.md) | LiteLLM for paid models, one key per workspace | Accepted |
| [0019](adr/0019-a-user-resource-with-a-home-server.md) | A `User` resource with a home server | Accepted |
| [0020](adr/0020-the-gateway-asks-the-controller-deletes-disks.md) | The gateway only asks for a kept disk to be deleted | Proposed |
| [0021](adr/0021-api-keys-for-tools-outside.md) | API keys for tools outside | Proposed |
| [0022](adr/0022-call-it-a-sandbox.md) | Call it a sandbox | Proposed |
| [0023](adr/0023-the-home-server-holds-no-work.md) | The home server holds no work | Proposed |
| [0024](adr/0024-github-sign-in-in-the-sandbox.md) | GitHub sign-in in the sandbox | Proposed |
| [0025](adr/0025-a-content-security-policy-at-the-gateway.md) | A Content-Security-Policy at the gateway | Proposed |
| [0026](adr/0026-names-per-user.md) | Sandbox names belong to their user | Proposed |
| [0027](adr/0027-sign-in-through-a-dialog.md) | Sign in through a dialog | Proposed |
| [0030](adr/0030-a-project-comes-and-goes-with-its-sandbox.md) | A project comes and goes with its sandbox | Proposed |

Locally on Windows, the same image can run under Docker through agent-workspace. Paseo can also run natively for repositories that don't need isolation.

## 5. Risks

| Risk | Effect | Answer |
| --- | --- | --- |
| Codex's sandbox still fails somewhere in gVisor | Codex would need its own sandbox off, leaving only the pod boundary | passed: test A, with patched gVisor |
| Parallel Codex commands collide | some commands fail at random | retry, or run `runsc` with PR 17815 |
| Anthropic changes subscription rules | the Agent SDK route could cost extra | the June change is only paused; OpenCode and Codex remain |
| Paseo is abandoned | no fixes | Apache-2.0, native sessions, T3 Code or an ACP client as replacement |
| Agent edits its own guard configuration | callguard is bypassed | root-owned managed configuration in the image |
| Subscription login leaks from a pod | someone else can use the plan | egress allowlist, one login per sandbox, revoke when in doubt |
| Volumes left behind after deletes | storage leaks | users delete them in the plugin; `kaw delete` names the one that stays |

## 6. Open questions

See [decisions still needed](plan.md#decisions-still-needed) in the plan. Also open: **which open models, and served from where?** The list is `litellm.models` of the chart, empty by default.

## 7. Order of work

The [plan](plan.md) has the steps and the [roadmap](roadmap.md) their state.
