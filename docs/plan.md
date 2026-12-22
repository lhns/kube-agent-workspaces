# Plan

Status: proposed, 2026-12-22. It has two parts: tests that could prove the design wrong, then the build. The [roadmap](roadmap.md) tracks progress, and the [decisions](adr/README.md) hold the reasons.

## What a user can do

One platform with one address and one sign-in. Everything a user owns, whether a workspace or an API key, has an owner, access rights and a budget.

| A user can | Handled by | Build step |
| --- | --- | --- |
| sign in | Authelia, gateway | 8 |
| connect their Claude, ChatGPT or other account | sign-in plugin in the workspace, Paseo | 9 |
| create, pause and delete workspaces, one per project | plugin, controller | 6, 9 |
| chat with Claude, Codex or an open model, and switch between them | Paseo, image | 7 |
| give a workspace access to repositories and services | grants, its proxy | 11 to 13 |
| see costs per workspace, project and in total, and set budgets | LiteLLM, controller, plugin | 9, 11 |
| get an API key for an IDE | LiteLLM, gateway, plugin | 15 |

The subscriptions for Claude and ChatGPT stay the user's own, one login per workspace, and never become an API key.

## What gets built

```text
 browser --> Traefik + Authelia --> gateway --> home server (one per user, Paseo UI, no agents)
                                                  |  lists and controls only this user's sandboxes
                                                  v
                                     sandbox a      sandbox b      (gVisor, own volume, own logins)
                                         |              |
                                     iron-proxy a   iron-proxy b   (holds that sandbox's credentials)
                                         |              |
                                     GitHub, LiteLLM, Kubernetes, own services

 controller: turns a Workspace object into Sandbox + identity + iron-proxy + network rules
 the plugin calls the gateway's API, which writes Workspace objects; so do administrators (CLI) and later switchboard
```

| Part | Own code? |
| --- | --- |
| Paseo as UI and session server | no, unmodified |
| Paseo plugin with the pages Workspaces, Usage and API keys | yes, small |
| Gateway: login headers, one home server per user, the user API | yes, copied from kube-webtop-workspaces |
| Controller and `Workspace` resource | yes |
| CLI | yes, small |
| Pods, volumes, suspend | no, agent-sandbox |
| Credentials | no, iron-proxy |
| Paid models, costs, budgets, API keys | no, LiteLLM |
| Image, Helm chart, callguard adapter for Codex | yes |

Rules that hold everywhere:

1. A user's own token never enters a sandbox. The gateway removes the Authelia cookie and the `Authorization` header.
2. A sandbox has one owner and one identity, and never more rights than its owner.
3. Only the gateway reaches a home server, only that home server reaches its user's sandboxes, and only a sandbox reaches its own proxy.
4. The browser loads the UI from the home server, never from a sandbox.
5. Volumes are kept on delete, and sandbox names are never reused. Otherwise a new sandbox could get an old one's volume and logins.
6. Paseo's relay is off.

## Part 1: tests

All run in the namespace `agent-test`. Steps 0 and 1 have passed, and steps 2 to 4 are under way ([results](test-results.md)). "You" marks what only the owner can do.

### Step 0: access

You apply [`access.yaml`](../test/manifests/access.yaml) and run [`make-kubeconfig.sh`](../test/make-kubeconfig.sh). Done when the tester account can create a `Sandbox` in `agent-test`, and can't read other namespaces.

### Step 1: harnesses in gVisor

[Test A](test-plan.md#test-a-harnesses-in-gvisor). Start Claude Code, Codex, OpenCode and omp, then run Codex's own command sandbox once and 32 times in parallel.

- **Pass:** all start and Codex's sandbox works. Failures only in the parallel run are acceptable.
- **Fail:** the choice of gVisor is open again ([ADR 0006](adr/0006-keep-gvisor.md)).
- **You:** sign in to Claude Code and Codex in the pod.

### Step 2: one sandbox with Paseo

[Test B](test-plan.md#test-b-a-frontend-in-a-pod). Chat, permission prompts, questions, subagents, restart, suspend and resume, memory.

- **Pass:** every check, or a known workaround.
- **Fail:** run the same test with T3 Code ([ADR 0004](adr/0004-paseo-as-the-first-frontend.md)).
- **You:** sign in, and judge whether the interface is good enough.

### Step 3: one home server with two sandboxes

[Test C](test-plan.md#test-c-one-home-server-two-sandboxes). Both sandboxes appear in one UI; one is paused, resumed and deleted.

- **Pass:** chat, terminal and file download work through the home server, and a sandbox can't load its own plugin into the UI.
- **Fail:** a small patch to Paseo if only the plugin or cleanup checks fail; otherwise a fork or another frontend.

### Step 4: credentials through iron-proxy

[Test D](test-plan.md#test-d-iron-proxy). Two sandboxes, each with its own proxy.

- **Pass:** a placeholder becomes a real credential, every harness completes a model call through the proxy, nothing gets around it, and sandbox a can't use proxy b.
- **Fail:** if memory is the problem, share one proxy in tenancy mode. If a harness is the problem, its vendor traffic takes a separate path.

### Step 5: OpenCode or omp

The same task on the same open model, including `/goal`. **You** choose. Needs an API key for one open model, or egress to LiteLLM.

### Gate

You confirm or change the proposed ADRs. Building starts after that.

## Part 2: build

| Step | Contents | Done when |
| --- | --- | --- |
| 6 | `Workspace` resource and controller: owner, `Sandbox`, ServiceAccount, proxy, network rules, cleanup | a `Workspace` starts a working sandbox, and deleting it removes everything but the volume |
| 7 | Image with pinned harnesses, session server, ACP adapters and locked callguard settings | built in CI, and an agent can't change or skip the guard |
| 8 | Gateway and home servers, sign-in through Authelia | two users each see only their own sandboxes, and no login cookie arrives in a sandbox |
| 9 | Paseo plugin | create, pause, resume and delete work from the UI; usage is visible per workspace and in total |
| 10 | Helm chart, deployed through k0s-flux | a fresh install works from the chart alone |
| 11 | a: LiteLLM key, cost and budget per workspace, first in the CLI, before steps 8 and 9. b: GitHub tokens | a: two workspaces show separate costs, and one with a used-up budget is refused. b: a push works to an allowed repository and fails to another |
| 12 | Kubernetes API and own services | a sandbox reaches only what it was granted, and the log names sandbox and owner |
| 13 | SSH with short-lived certificates | login works on a granted host, fails elsewhere, and stops after the sandbox is deleted |
| 14 | switchboard creates `Workspace` objects | a switchboard session runs in a sandbox |
| 15 | API keys for IDEs, with expiry, budget and model list | an IDE works with a key, and stops when it expires or its budget is used up |

callguard's Codex adapter doesn't depend on the tests and can be built at any time, in the callguard repository.

## Not in version 1

- **Acting as the user in Authelia apps.** It needs token exchange, which Authelia lists as planned.
- **Desktop and phone apps.** They need device pairing through a self-hosted relay.
- **Sandboxes shared between users.**

## Decisions still needed

1. Should Claude and ChatGPT traffic stay encrypted through the proxy? Suggested: yes, through a second proxy that only checks host names.
2. OpenBao as the issuer of SSH certificates? Suggested: yes, at step 13.
3. Browser first? Suggested: yes.
4. Who will the users be? Anthropic allows people to sign in with their own plan to the unmodified Claude Code. For a company, API or team plans are the safer basis.
