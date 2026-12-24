# Roadmap

Everything between the GENERATED markers is rebuilt from `roadmap/nodes.yaml`; edit that file, not the regions. Text outside the markers is kept.

## Legend

<!-- BEGIN GENERATED: legend -->
```mermaid
flowchart TB
    %% legend
    subgraph lg_g0["Done: colour is the rating"]
        direction LR
        lg_s0["✔ very successful"]
        lg_s1["✔ successful, or fixed"]
        lg_s2["✔ mixed"]
        lg_s3["✔ bad (regression)"]
        lg_s4["✔ done, not rated"]
    end
    subgraph lg_g1["Closed"]
        direction LR
        lg_s5["✖ dead end"]
        lg_s6["↷ superseded"]
    end
    subgraph lg_g2["Open: colour is the state"]
        direction LR
        lg_s7["▶ in progress"]
        lg_s8["⏳ built, waiting"]
        lg_s9["○ next"]
        lg_s10["⛔ blocked"]
        lg_s11["⏸ parked"]
        lg_s12>"⚠ open, never rated"]
    end
    subgraph lg_shape["Shape: kind"]
        direction LR
        lg_k0["○ feature"]
        lg_k1["○ research"]
        lg_k2[/"○ experiment"/]
        lg_k3>"⚠ defect"]
        lg_k4{{"○ owner-decision<br/>(open, not drawn)"}}
        lg_k5{{"✔ owner-decision<br/>(decided)"}}
    end
    subgraph lg_edge["Arrow (in the trees every arrow points down, forward in time)"]
        direction LR
        lg_e0a["prerequisite"]
        lg_e0b["depends on it"]
        lg_e1a["old design"]
        lg_e1b["replaced by"]
        lg_e2a["rated node"]
        lg_e2b["qualified by a later finding"]
    end
    lg_g0 ~~~ lg_g1 ~~~ lg_g2 ~~~ lg_shape ~~~ lg_edge
    lg_e0a --> lg_e0b
    lg_e1a -.-> lg_e1b
    lg_e2a -.-> lg_e2b
    linkStyle 6 stroke:#e69500,stroke-width:3px,stroke-dasharray:2 3
    classDef vsucc fill:#2e9e4f,stroke:#1b6b34,color:#fff
    classDef succ fill:#bfe8c8,stroke:#2e9e4f,color:#111
    classDef mixed fill:#ffd37a,stroke:#c98a00,color:#111
    classDef bad fill:#f28b82,stroke:#b3261e,color:#111
    classDef dead fill:#e6e6e6,stroke:#777,stroke-dasharray:5 5,color:#555
    classDef inprog fill:#a8cdf5,stroke:#1f6fc5,color:#111
    classDef next fill:#fff,stroke:#333,color:#111
    classDef blocked fill:#fff,stroke:#b3261e,stroke-dasharray:2 2,color:#111
    classDef parked fill:#f3f3f3,stroke:#999,color:#555
    classDef unrated fill:#fff,stroke:#333,stroke-dasharray:1 3,color:#111
    classDef gate fill:#d9c2f0,stroke:#7b3fb5,color:#111
    classDef decided fill:#ece0f7,stroke:#7b3fb5,stroke-dasharray:2 2,color:#111
    classDef finding fill:#ffe0b2,stroke:#d84315,stroke-width:2px,color:#111
    classDef waiting fill:#e3f2fd,stroke:#1f6fc5,stroke-dasharray:5 5,color:#111
    class lg_s0 vsucc
    class lg_s1 succ
    class lg_s2 mixed
    class lg_s3 bad
    class lg_s4 unrated
    class lg_s5,lg_s6 dead
    class lg_s7 inprog
    class lg_s8 waiting
    class lg_s9,lg_k0,lg_k1,lg_k2,lg_e0a,lg_e0b,lg_e1a,lg_e1b,lg_e2a,lg_e2b next
    class lg_s10 blocked
    class lg_s11 parked
    class lg_s12,lg_k3 finding
    class lg_k4 gate
    class lg_k5 decided
```

Owner calls are the purple shape. A decided owner call is drawn in the overview only, never in the track trees; an open one is listed under *Waiting on the owner*. The prefix on an overview box is its track. A prerequisite implied by a longer chain is not drawn; the node tables keep every edge.
<!-- END GENERATED: legend -->

## Ratings

<!-- BEGIN GENERATED: ratings -->
0 of 3 rated nodes are confirmed by the owner.

Not yet confirmed: `sandbox-harness-test`, `frontend-openagents`, `sandbox-gvisor-build`.
<!-- END GENERATED: ratings -->

## Overview

<!-- BEGIN GENERATED: overview -->
```mermaid
flowchart TB
    subgraph bd_0["Oct 2026"]
        sandbox_loopback_bug>"sandbox · ✔ Codex<br/>sandbox failed in<br/>gVisor"]
    end
    subgraph bd_1["Nov 2026"]
        sandbox_parallel_bug>"sandbox · ⚠ Parallel<br/>Codex commands can<br/>fail"]
    end
    subgraph bd_2["Dec 2026"]
        ops_survey["ops · ✔ Survey of<br/>existing projects"]
        secrets_proxy_choice{{"secrets · ✔ iron-proxy<br/>handles the secrets"}}
        ops_cluster_access{{"ops · ✔ Give access to<br/>a test namespace"}}
        sandbox_harness_test[/"sandbox · ✔ Test the<br/>harnesses in gVisor"/]
        sandbox_image["sandbox · ✔ Workspace<br/>container image"]
        spawn_controller["spawn · ✔ Controller<br/>that creates sandboxes"]
        frontend_home_server["frontend · ✔ A home<br/>server for each user"]
        sandbox_gvisor_build["sandbox · ✔ Build and<br/>roll out patched<br/>gVisor"]
    end
    subgraph bd_3["Now (in progress)"]
        guard_codex_adapter["guard · ⏳ callguard<br/>support for Codex"]
        frontend_paseo_test[/"frontend · ▶ Test one<br/>Paseo sandbox"/]
        frontend_home_test[/"frontend · ▶ Test one<br/>UI for two sandboxes"/]
        secrets_proxy_test[/"secrets · ▶ Test<br/>credentials through<br/>iron-proxy"/]
        secrets_proxy["secrets · ▶ One proxy<br/>for each sandbox"]
        frontend_gateway["frontend · ⏳ Sign in<br/>and reach the UI"]
    end
    subgraph bd_4["Later (blocked or parked)"]
        sandbox_openshell[/"sandbox · ⏸ OpenShell<br/>as the sandbox layer"/]
        harness_acp_layer["harness · ⏸ One<br/>interface to every<br/>harness"]
        spawn_switchboard["spawn · ⏸ switchboard<br/>on top"]
        secrets_ssh["secrets · ⛔ SSH login<br/>for sandboxes"]
    end
    sandbox_loopback_bug ~~~ sandbox_parallel_bug
    sandbox_parallel_bug ~~~ ops_survey
    ops_survey ~~~ secrets_proxy_choice
    ops_survey ~~~ ops_cluster_access
    secrets_proxy_choice ~~~ sandbox_harness_test
    ops_cluster_access ~~~ sandbox_harness_test
    sandbox_harness_test ~~~ sandbox_image
    sandbox_harness_test ~~~ spawn_controller
    sandbox_image ~~~ frontend_home_server
    spawn_controller ~~~ sandbox_gvisor_build
    frontend_home_server ~~~ guard_codex_adapter
    sandbox_gvisor_build ~~~ frontend_paseo_test
    guard_codex_adapter ~~~ frontend_home_test
    frontend_paseo_test ~~~ secrets_proxy_test
    frontend_paseo_test ~~~ secrets_proxy
    frontend_home_test ~~~ frontend_gateway
    secrets_proxy_test ~~~ frontend_gateway
    secrets_proxy ~~~ frontend_gateway
    frontend_gateway ~~~ sandbox_openshell
    frontend_gateway ~~~ harness_acp_layer
    frontend_gateway ~~~ spawn_switchboard
    sandbox_openshell ~~~ secrets_ssh
    harness_acp_layer ~~~ secrets_ssh
    spawn_switchboard ~~~ secrets_ssh
    ops_survey --> secrets_proxy_choice
    ops_survey --> ops_cluster_access
    ops_cluster_access --> sandbox_harness_test
    sandbox_harness_test --> sandbox_image
    secrets_proxy_choice --> spawn_controller
    spawn_controller --> frontend_home_server
    ops_survey --> guard_codex_adapter
    sandbox_harness_test --> frontend_paseo_test
    frontend_paseo_test --> frontend_home_test
    secrets_proxy_choice --> secrets_proxy_test
    sandbox_harness_test --> secrets_proxy_test
    spawn_controller --> secrets_proxy
    frontend_home_server --> frontend_gateway
    sandbox_image --> harness_acp_layer
    spawn_controller --> spawn_switchboard
    secrets_proxy --> secrets_ssh
    classDef vsucc fill:#2e9e4f,stroke:#1b6b34,color:#fff
    classDef succ fill:#bfe8c8,stroke:#2e9e4f,color:#111
    classDef mixed fill:#ffd37a,stroke:#c98a00,color:#111
    classDef bad fill:#f28b82,stroke:#b3261e,color:#111
    classDef dead fill:#e6e6e6,stroke:#777,stroke-dasharray:5 5,color:#555
    classDef inprog fill:#a8cdf5,stroke:#1f6fc5,color:#111
    classDef next fill:#fff,stroke:#333,color:#111
    classDef blocked fill:#fff,stroke:#b3261e,stroke-dasharray:2 2,color:#111
    classDef parked fill:#f3f3f3,stroke:#999,color:#555
    classDef unrated fill:#fff,stroke:#333,stroke-dasharray:1 3,color:#111
    classDef gate fill:#d9c2f0,stroke:#7b3fb5,color:#111
    classDef decided fill:#ece0f7,stroke:#7b3fb5,stroke-dasharray:2 2,color:#111
    classDef finding fill:#ffe0b2,stroke:#d84315,stroke-width:2px,color:#111
    classDef waiting fill:#e3f2fd,stroke:#1f6fc5,stroke-dasharray:5 5,color:#111
    class ops_survey,sandbox_image,frontend_home_server,spawn_controller unrated
    class sandbox_loopback_bug,sandbox_harness_test,sandbox_gvisor_build succ
    class sandbox_parallel_bug finding
    class sandbox_openshell,harness_acp_layer,spawn_switchboard parked
    class frontend_paseo_test,secrets_proxy,frontend_home_test,secrets_proxy_test inprog
    class guard_codex_adapter,frontend_gateway waiting
    class secrets_proxy_choice,ops_cluster_access decided
    class secrets_ssh blocked
```
<!-- END GENERATED: overview -->

## In plain words

<!-- BEGIN GENERATED: plain-words -->
| title | status | in plain words |
|---|---|---|
| Codex sandbox failed in gVisor | ✔ fixed | gVisor set up new networks differently from Linux, which stopped Codex's command sandbox. Fixed upstream and in the cluster's release. |
| Parallel Codex commands can fail | ⚠ open | gVisor shares an internal ID between sandboxed commands, so commands that start at the same moment can collide. Measured: 0 of 60 one by one, 6 to 37 failures per run in parallel. Fixed on the cluster by our patched build. |
| Test the harnesses in gVisor | ✔ done · successful | Every harness runs, once a seccomp profile is left out of the pod. The parallel failures seen here are fixed by the patched gVisor. |
| OpenShell as the sandbox layer | ⏸ parked | NVIDIA's project brings secret injection and a spawn API, but needs Landlock, a Linux security feature that gVisor only has for testing so far. |
| Workspace container image | ✔ done · unrated | One image with the harnesses and the frontend's server at fixed versions. The ACP adapters and callguard are not in it yet. |
| Codex outside, its commands inside | ⏸ parked | Keep Codex and its login on a trusted machine and run only its commands in a pod. |
| Build and roll out patched gVisor | ✔ done · successful | The cluster's own gVisor release plus this one fix, built as the same kind of archive that the workers already download. |
| Test one Paseo sandbox | ▶ in progress | Paseo is an app that controls several coding agents. Check that it works in a pod and that sessions survive a restart. |
| Test T3 Code in a pod | ⏸ parked | The alternative frontend. It would need a fork to show several sandboxes in one place. |
| Test Apache Maka in a pod | ⏸ parked | A young competitor of Paseo with its own agent, a web page and a phone app. Today it turns off the permission prompts of Claude Code and Codex. |
| Choose the frontend | ⛔ blocked | Paseo unmodified, patched or forked, or T3 Code, after using it. |
| Test one UI for two sandboxes | ▶ in progress | One small Paseo server per user shows all of that user's sandboxes, without a login for each. |
| Browser before native apps | ○ next | The browser works with the Authelia login. Desktop and phone apps would need pairing for each device. |
| A home server for each user | ✔ done · unrated | Each user gets their own Paseo server that lists only their workspaces, on a private network. |
| Sign in and reach the UI | ⏳ waiting | A gateway sends each signed-in user to their own server and keeps their login out of the sandboxes. |
| Manage sandboxes and costs | ⏳ waiting | One page in Paseo where users create, open, stop, restore and delete their sandboxes and see what their models cost. |
| API keys for IDEs | ⛔ blocked | Users create a key for a tool outside the platform, with an expiry, a budget and chosen models. Paid models only, never a subscription. |
| Sign-in buttons for the accounts | ⏳ waiting | Users connect their own accounts from the UI instead of a terminal. The login is the vendor's own, and stays in the workspace. |
| Start a project with its sandbox | ⏳ waiting | A project is created together with its isolated machine, and nothing can be put where no agent can run. |
| Stop leaks through the browser | ⏳ waiting | What an agent shows in a file or chat cannot send data out through the browser or read the clipboard. |
| Compare OpenCode and omp | ▶ in progress | Give both harnesses the same task on the same open model, including the /goal command. |
| Choose the open-model harness | ⛔ blocked | OpenCode or omp. Pi was left out because it has no permissions or subagents. |
| One interface to every harness | ⏸ parked | ACP is an open standard between a frontend and a coding agent. With it, any frontend could be put on top of any agent, instead of each frontend having its own way to drive each agent. |
| callguard support for Codex | ⏳ waiting | callguard checks each command before an agent runs it. Codex is the one harness here it doesn't cover yet. |
| Guard settings agents can't change | ⛔ blocked | Put callguard, its policy and the hook settings into the image, owned by root. |
| iron-proxy handles the secrets | ✔ done · n/a | An existing proxy adds the real credentials outside the pod, instead of building one for switchboard now. |
| One proxy for each sandbox | ▶ in progress | Every sandbox has its own identity and its own proxy that holds its credentials. |
| Short-lived GitHub tokens | ⛔ blocked | Each sandbox can push only to its own repositories, with tokens that expire. |
| Test credentials through iron-proxy | ▶ in progress | The proxy adds real credentials outside the sandbox. Check that every harness works through it and that nothing gets around it. |
| Reach Kubernetes and own services | ⛔ blocked | Services check the sandbox's identity and see which user owns it. |
| OpenBao for SSH certificates | ○ next | OpenBao is a secrets server that could issue SSH certificates valid for minutes. It would be one more sensitive service to run. |
| SSH login for sandboxes | ⛔ blocked | A sandbox logs in to other machines with a certificate that names it and its owner. |
| switchboard on top | ⏸ parked | switchboard, the control plane for many agent sessions, creates sandboxes for its own tasks. |
| Controller that creates sandboxes | ✔ done · unrated | Turns a short description with an owner into a sandbox, its identity, its proxy and its network rules. |
| Command line tool for sandboxes | ▶ in progress | Creates, pauses, resumes and deletes sandboxes from a terminal. Opening isn't built. |
| Survey of existing projects | ✔ done · unrated | Looked for ready-made parts for every layer, so that little has to be built. Read from source, nothing run. |
| Confirm the proposed decisions | ○ next | ADRs 0001–0006, 0008, 0009, 0011, 0013 and 0015 are proposals until the owner confirms them. |
| Give access to a test namespace | ✔ done · n/a | One namespace and one limited account, so that the tests can run on the cluster. |
<!-- END GENERATED: plain-words -->

## Ready now

<!-- BEGIN GENERATED: ready-now -->
_None._
<!-- END GENERATED: ready-now -->

## Running

<!-- BEGIN GENERATED: running -->
**cluster**

- `frontend-paseo-test`: Test one Paseo sandbox
- `harness-open-model-test`: Compare OpenCode and omp
- `secrets-proxy`: One proxy for each sandbox
- `frontend-home-test`: Test one UI for two sandboxes
- `secrets-proxy-test`: Test credentials through iron-proxy

**local**

- `spawn-cli`: Command line tool for sandboxes
<!-- END GENERATED: running -->

## Built, waiting

<!-- BEGIN GENERATED: built-waiting -->
**a review and release of callguard pull request 1**

- `guard-codex-adapter`: callguard support for Codex

**a second user**

- `frontend-gateway`: Sign in and reach the UI

**the version with pull request 7 on the cluster**

- `frontend-plugin`: Manage sandboxes and costs
- `frontend-sandbox-first`: Start a project with its sandbox
- `frontend-content-policy`: Stop leaks through the browser

**a real sign-in through the button on the cluster**

- `frontend-account-login`: Sign-in buttons for the accounts
<!-- END GENERATED: built-waiting -->

## Waiting on the owner

<!-- BEGIN GENERATED: waiting-on-owner -->
- `ops-accept-design`: Confirm the proposed decisions
- `frontend-choice`: Choose the frontend
- `harness-open-model-choice`: Choose the open-model harness
- `frontend-browser-first`: Browser before native apps
- `secrets-ssh-issuer`: OpenBao for SSH certificates
<!-- END GENERATED: waiting-on-owner -->

## Timeline

<!-- BEGIN GENERATED: timeline -->
[The timeline](roadmap/timeline.md) shows every dated node as a bar from its start to its end.

Generated on 2026-12-24.
<!-- END GENERATED: timeline -->

## Done, by month

<!-- BEGIN GENERATED: done-by-month -->
<details><summary><b>Dec 2026</b>: 16 done, 1 abandoned</summary>

- `frontend-home-server`: A home server for each user (✔ done · unrated). Each user gets their own Paseo server that lists only their workspaces, on a private network.
- `frontend-openagents`: OpenAgents as the frontend (✖ dead end). Its license now excludes Claude, and its main product is its own agent.
- `frontend-plugin-patch`: Block plugins that come from sandboxes (✔ done · unrated). An agent can change a plugin after the user approved it once, and the new code then runs in the user's browser. A small change to Paseo's web app would accept plugins only from the user's own home server.
- `ops-cluster-access`: Give access to a test namespace (✔ done · n/a). One namespace and one limited account, so that the tests can run on the cluster.
- `ops-name`: Name the project (✔ done · n/a). kube-agent-workspaces, a plain name in line with the owner's kube-webtop-workspaces.
- `ops-survey`: Survey of existing projects (✔ done · unrated). Looked for ready-made parts for every layer, so that little has to be built. Read from source, nothing run.
- `sandbox-gvisor-build`: Build and roll out patched gVisor (✔ done · successful). The cluster's own gVisor release plus this one fix, built as the same kind of archive that the workers already download.
- `sandbox-harness-test`: Test the harnesses in gVisor (✔ done · successful). Every harness runs, once a seccomp profile is left out of the pod. The parallel failures seen here are fixed by the patched gVisor.
- `sandbox-image`: Workspace container image (✔ done · unrated). One image with the harnesses and the frontend's server at fixed versions. The ACP adapters and callguard are not in it yet.
- `sandbox-namespace`: Namespace for long-lived workspaces (✔ done · unrated). A place in the cluster where agent pods may keep a volume, with its own outbound network rules.
- `sandbox-patch-gvisor`: Patch gVisor on the workers (✔ done · n/a). A pending upstream change fixes the failures of parallel Codex commands. The owner decided to run it before its release.
- `secrets-proxy-choice`: iron-proxy handles the secrets (✔ done · n/a). An existing proxy adds the real credentials outside the pod, instead of building one for switchboard now.
- `secrets-vendor-traffic`: Keep Claude and ChatGPT traffic encrypted (✔ done · n/a). The proxy opens all traffic or none. A second proxy that only checks host names would leave this traffic closed.
- `spawn-chart`: Helm chart (✔ done · unrated). Installs the gateway and the controller.
- `spawn-controller`: Controller that creates sandboxes (✔ done · unrated). Turns a short description with an owner into a sandbox, its identity, its proxy and its network rules.
- `spawn-cost-test`: Test LiteLLM keys and budgets (✔ done · unrated). LiteLLM is the server that would hold the paid model keys and count costs. It counts the agents' calls and stops at a limit, but only with locked-down keys, a fixed address for every model and a filter for request fields.
- `spawn-cost`: Track cost per workspace (✔ done · unrated). Every workspace gets its own LiteLLM key, so LiteLLM counts what it spends on paid models and can stop it at a limit.

</details>

<details><summary><b>Nov 2026</b>: 1 done</summary>

- `sandbox-loopback-bug`: Codex sandbox failed in gVisor (✔ fixed). gVisor set up new networks differently from Linux, which stopped Codex's command sandbox. Fixed upstream and in the cluster's release.

</details>
<!-- END GENERATED: done-by-month -->

## Tracks

<!-- BEGIN GENERATED: tracks -->
Each track has its own page with its tree, node table and per-node details.

- [sandbox - sandbox](roadmap/tracks/sandbox.md): 9 nodes (6 done, 1 in progress, 2 parked)
- [frontend - frontend](roadmap/tracks/frontend.md): 15 nodes (2 done, 7 in progress, 1 next, 2 blocked, 2 parked, 1 abandoned)
- [harness - harnesses](roadmap/tracks/harness.md): 3 nodes (1 in progress, 1 blocked, 1 parked)
- [guard - guard](roadmap/tracks/guard.md): 2 nodes (1 in progress, 1 blocked)
- [secrets - secrets](roadmap/tracks/secrets.md): 8 nodes (2 done, 2 in progress, 1 next, 3 blocked)
- [spawn - spawning](roadmap/tracks/spawn.md): 6 nodes (4 done, 1 in progress, 1 parked)
- [ops - project](roadmap/tracks/ops.md): 4 nodes (3 done, 1 next)
<!-- END GENERATED: tracks -->
