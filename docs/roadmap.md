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

Owner calls are the purple shape. A decided owner call is drawn; an open one is not, and is listed under *Waiting on the owner*. The prefix on an overview box is its track. A prerequisite implied by a longer chain is not drawn; the node tables keep every edge.
<!-- END GENERATED: legend -->

## Ratings

<!-- BEGIN GENERATED: ratings -->
0 of 10 rated nodes are confirmed by the owner.

Not yet confirmed: `sandbox-harness-test`, `frontend-openagents`, `secrets-proxy`, `frontend-home-server`, `spawn-controller`, `sandbox-gvisor-build`, `spawn-cost`, `spawn-cost-test`, `frontend-plugin-patch`, `spawn-cluster-test`.
<!-- END GENERATED: ratings -->

## Overview

<!-- BEGIN GENERATED: overview -->
```mermaid
flowchart TB
    subgraph bd_0["Week 41, 2026 (5-11 Oct)"]
        sandbox_loopback_bug>"sandbox · ✔ Codex<br/>sandbox failed in<br/>gVisor"]
    end
    subgraph bd_1["Week 52, 2026 (21-27 Dec)"]
        ops_survey["ops · ✔ Survey of<br/>existing projects"]
        secrets_proxy_choice{{"secrets · ✔ iron-proxy<br/>handles the secrets"}}
        sandbox_harness_test[/"sandbox · ✔ Test the<br/>harnesses in gVisor"/]
        spawn_controller["spawn · ✔ Controller<br/>that creates sandboxes"]
        frontend_home_server["frontend · ✔ A home<br/>server for each user"]
        sandbox_gvisor_build["sandbox · ✔ Build and<br/>roll out patched<br/>gVisor"]
        spawn_cost["spawn · ✔ Track cost<br/>per workspace"]
        spawn_cluster_test[/"spawn · ✔ Check<br/>isolation on the<br/>cluster"/]
        accounts_per_sandbox["accounts · ✔ One sign-<br/>in for each sandbox"]
        frontend_plugin["frontend · ✔ Manage<br/>sandboxes and costs"]
        spawn_defect_leaks>"spawn · ✔ Ways out<br/>past the proxy"]
        frontend_defect_first_use>"frontend · ✔ First use<br/>got the owner lost"]
        frontend_sandbox_first["frontend · ✔ Start a<br/>project with its<br/>sandbox"]
        frontend_defect_browser_leaks>"frontend · ✔ Sandbox<br/>content could leak<br/>data"]
        accounts_login_buttons["accounts · ✔ Sign-in<br/>buttons in the page"]
        frontend_defect_second_use>"frontend · ⚠ Second<br/>try was still<br/>confusing"]
        accounts_per_user_decision{{"accounts · ✔ Accounts<br/>belong to the user"}}
        frontend_projects_apart["frontend · ✔ Projects<br/>and sandboxes made<br/>independently"]
    end
    subgraph bd_2["Now (in progress)"]
        frontend_gateway["frontend · ⏳ Sign in<br/>and reach the UI"]
        accounts_sign_in_dialog["accounts · ▶ Sign-in<br/>dialog instead of a<br/>terminal"]
        accounts_model_selector["accounts · ▶ Sign in<br/>at the model selector"]
        frontend_project_flow["frontend · ▶ New<br/>project really opens a<br/>project"]
        sandbox_basics["sandbox · ▶ Everyday<br/>work without surprises"]
        accounts_switcher["accounts · ▶ Several<br/>accounts of one<br/>provider"]
    end
    subgraph bd_3["Later (blocked or parked)"]
        accounts_per_user["accounts · ⛔ Sign in<br/>once for all sandboxes"]
        frontend_web_preview["frontend · ⛔ See web<br/>apps from a sandbox"]
    end
    sandbox_loopback_bug ~~~ ops_survey
    ops_survey ~~~ secrets_proxy_choice
    ops_survey ~~~ sandbox_harness_test
    secrets_proxy_choice ~~~ spawn_controller
    sandbox_harness_test ~~~ spawn_controller
    spawn_controller ~~~ frontend_home_server
    spawn_controller ~~~ sandbox_gvisor_build
    spawn_controller ~~~ spawn_cost
    frontend_home_server ~~~ spawn_cluster_test
    sandbox_gvisor_build ~~~ accounts_per_sandbox
    spawn_cost ~~~ frontend_plugin
    spawn_cluster_test ~~~ spawn_defect_leaks
    accounts_per_sandbox ~~~ frontend_defect_first_use
    frontend_plugin ~~~ frontend_defect_first_use
    spawn_defect_leaks ~~~ frontend_sandbox_first
    frontend_defect_first_use ~~~ frontend_defect_browser_leaks
    frontend_defect_first_use ~~~ accounts_login_buttons
    frontend_sandbox_first ~~~ frontend_defect_second_use
    frontend_defect_browser_leaks ~~~ accounts_per_user_decision
    accounts_login_buttons ~~~ frontend_projects_apart
    frontend_defect_second_use ~~~ frontend_gateway
    accounts_per_user_decision ~~~ accounts_sign_in_dialog
    frontend_projects_apart ~~~ accounts_model_selector
    frontend_gateway ~~~ frontend_project_flow
    accounts_sign_in_dialog ~~~ sandbox_basics
    accounts_model_selector ~~~ accounts_switcher
    frontend_project_flow ~~~ accounts_per_user
    sandbox_basics ~~~ frontend_web_preview
    accounts_switcher ~~~ frontend_web_preview
    ops_survey --> secrets_proxy_choice
    secrets_proxy_choice --> spawn_controller
    spawn_controller -.-> spawn_defect_leaks
    spawn_controller --> frontend_home_server
    frontend_home_server -.-> frontend_defect_browser_leaks
    spawn_controller --> spawn_cost
    frontend_home_server --> spawn_cluster_test
    sandbox_harness_test --> accounts_per_sandbox
    accounts_per_sandbox -.-> accounts_per_user
    frontend_plugin -.-> frontend_defect_first_use
    frontend_plugin --> frontend_sandbox_first
    frontend_defect_first_use --> frontend_sandbox_first
    frontend_sandbox_first -.-> frontend_defect_second_use
    frontend_plugin --> accounts_login_buttons
    accounts_per_sandbox --> accounts_login_buttons
    accounts_login_buttons -.-> frontend_defect_second_use
    accounts_per_sandbox --> accounts_per_user_decision
    frontend_home_server --> frontend_gateway
    accounts_login_buttons --> accounts_model_selector
    frontend_sandbox_first --> frontend_project_flow
    accounts_per_user_decision --> accounts_per_user
    accounts_sign_in_dialog --> accounts_per_user
    linkStyle 31,33,38,41,44 stroke:#e69500,stroke-width:3px,stroke-dasharray:2 3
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
    class ops_survey,frontend_plugin,frontend_sandbox_first,accounts_per_sandbox,accounts_login_buttons,frontend_projects_apart unrated
    class sandbox_loopback_bug,sandbox_harness_test,frontend_home_server,spawn_controller,sandbox_gvisor_build,spawn_cost,spawn_cluster_test,spawn_defect_leaks,frontend_defect_first_use,frontend_defect_browser_leaks succ
    class secrets_proxy_choice,accounts_per_user_decision decided
    class frontend_gateway waiting
    class frontend_defect_second_use finding
    class accounts_sign_in_dialog,accounts_model_selector,accounts_switcher,frontend_project_flow,sandbox_basics inprog
    class accounts_per_user,frontend_web_preview blocked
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
| Codex outside, its commands inside | ⏸ parked | Keep Codex and its login on a trusted machine and run only its commands in a pod. |
| Build and roll out patched gVisor | ✔ done · successful | The cluster's own gVisor release plus this one fix, built as the same kind of archive that the workers already download. |
| Everyday work without surprises | ▶ in progress | Codex gets internet access, agents continue after a restart, more languages can install packages, and a sandbox says when it ran out of memory. |
| Sandboxes start faster | ○ next | A new or stopped sandbox takes about 45 to 50 seconds to be ready, which should become much less. |
| Own settings in every sandbox | ○ next | Git config and CLAUDE.md are entered once in the settings, and each sandbox has a switch to use them. Skills and tool connections (MCP) may follow. |
| Your own setup in every sandbox | ○ next | Your instructions, skills, settings and programs are typed once in the settings and appear in every sandbox that uses them. |
| Kata loses names for commits | ⚠ open | When a Git account is changed while a Kata sandbox runs, the file with the names for its commits disappears until a restart. |
| Test one Paseo sandbox | ▶ in progress | Paseo is an app that controls several coding agents. Check that it works in a pod and that sessions survive a restart. |
| Test T3 Code in a pod | ⏸ parked | The alternative frontend. It would need a fork to show several sandboxes in one place. |
| Test Apache Maka in a pod | ⏸ parked | A young competitor of Paseo with its own agent, a web page and a phone app. Today it turns off the permission prompts of Claude Code and Codex. |
| Choose the frontend | ⛔ blocked | Paseo unmodified, patched or forked, or T3 Code, after using it. |
| Test one UI for two sandboxes | ▶ in progress | One small Paseo server per user shows all of that user's sandboxes, without a login for each. |
| Browser before native apps | ○ next | The browser works with the Authelia login. Desktop and phone apps would need pairing for each device. |
| A home server for each user | ✔ done · successful ⚠ | Each user gets their own Paseo server that lists only their workspaces, on a private network. |
| Sign in and reach the UI | ⏳ waiting | A gateway sends each signed-in user to their own server and keeps their login out of the sandboxes. |
| Manage sandboxes and costs | ✔ done · unrated ⚠ | One page in Paseo where users create, open, stop and delete their sandboxes and see what their models cost. |
| API keys for IDEs | ⛔ blocked | Users create a key for a tool outside the platform, with an expiry, a budget and chosen models. Paid models only, never a subscription. |
| Start a project with its sandbox | ✔ done · unrated ⚠ | A project is created together with its isolated machine, and nothing can be put where no agent can run. |
| Stop leaks through the browser | ⏳ waiting | What an agent shows in a file or chat cannot send data out through the browser or read the clipboard. |
| First use got the owner lost | ✔ fixed | "Workspace" meant two things, new projects landed on a server without agents, and deleting a sandbox left a broken project behind. |
| Second try was still confusing | ⚠ open | "New project" made a sandbox but no project, the sign-in sat on the sandbox instead of the model selector, one provider was highlighted for no reason, and a sign-in terminal opened and stayed open. |
| Sandbox content could leak data | ✔ fixed | Outside images and HTML previews from a sandbox could carry data out through the user's browser, and terminal output could read the clipboard. Both are closed. |
| Deleted sandbox leaves endless spinner | ⚠ open | When a sandbox is deleted while one of its pages is open, that page loads forever. Clicking "Sandboxes" gets out of it. |
| Leave a deleted sandbox's page | ⏸ parked | A first fix for the endless spinner. It also threw users out of sandboxes that still exist, so it was not merged. |
| New project really opens a project | ▶ in progress | "New project" creates the sandbox, waits for it and opens the project, instead of stopping at a sandbox. |
| Projects and sandboxes made independently | ✔ done · unrated | A project can be made in any sandbox or a new one, and a sandbox without a project. |
| A second interface beside Paseo | ▶ in progress | An interface built from the source of T3 Code works on the same sandboxes and accounts, and is off by default. |
| A public Paseo fork without the platform | ▶ in progress | Our general improvements work in a plain Paseo, in a fork of its own. |
| Speak to the agents | ○ next | Dictation and voice mode work in every sandbox, through one speech service for all. |
| See web apps from a sandbox | ⛔ blocked | A web app that an agent starts can be opened in the user's browser. Today Paseo shows a link that points to the user's own computer. |
| Start a stopped sandbox in place | ⛔ blocked | Opening a project whose sandbox is stopped leads nowhere today. It should offer a start button. |
| Show a sandbox's real state | ○ next | Say clearly what is wrong or outdated: warnings also while a sandbox runs, the real disk size, an old version, a full cluster. |
| Tell users when agents need them | ○ next | A message on the phone or in the browser when an agent is done or has a question. |
| Hide what does not apply | ○ next | Some controls can't work here: several Paseo menus and settings. Costs show even for people who only use subscriptions. |
| Forgiving repository addresses | ○ next | A wrong address or branch is reported as "sign in to GitHub" and can't be corrected, and short or git@ addresses are refused. |
| Say when the sign-in expired | ○ next | When the web sign-in runs out, the page looks like a broken connection. It should ask the user to sign in again. |
| One name for each project | ⛔ blocked | A project, its sandbox and its folder show up under three names today. |
| Offer our changes to Paseo | ○ next | We carry several changes to Paseo and have to adapt them to every release. What is useful to others should go into Paseo itself. |
| A door without the sign-in | ○ next | An IDE can't pass the web sign-in, so API keys need an address of their own that is reachable without it. |
| One sign-in for each sandbox | ✔ done · unrated | Each user signs in to Claude and ChatGPT inside every sandbox, and the login stays there. With one sandbox per project this means signing in again for each project. |
| Sign-in buttons in the page | ✔ done · unrated ⚠ | A button on the sandbox starts the vendor's own sign-in command in a visible terminal, so nobody has to type a command. |
| Accounts belong to the user | ✔ done · n/a | A user signs in to an account once and all their sandboxes can use it. Several accounts of one provider are possible, and signing in again always is. |
| Sign-in dialog instead of a terminal | ▶ in progress | A button opens the provider's page, and the code goes into a plain dialog. The vendor's own command still runs underneath. |
| Sign in at the model selector | ▶ in progress | The sign-in button sits where a user picks a model and notices that none is available. The sign-ins become a plugin of their own. |
| Sign in once for all sandboxes | ⛔ blocked | The login is made in a temporary sandbox, kept with the user, and used by all their sandboxes. Signing in again is possible at any time. |
| Several accounts of one provider | ▶ in progress | For example a work and a private Claude account, each its own entry in the model selector. |
| Git accounts, GitHub and Forgejo | ▶ in progress | Sign in once to GitHub or a Git server of your own, and choose for each sandbox which account it uses. The token stays outside. |
| Share one ChatGPT login | ○ next | Codex allows a login file on one machine only, so handing one login to all sandboxes needs another way. Until then Codex is signed in per sandbox. |
| Own API keys for models | ▶ in progress | A user adds a provider's address and key once and can use its models in all their sandboxes, without an agent seeing the key. |
| Compare OpenCode and omp | ▶ in progress | Give both harnesses the same task on the same open model, including the /goal command. |
| Choose the open-model harness | ⛔ blocked | OpenCode or omp. Pi was left out because it has no permissions or subagents. |
| One interface to every harness | ⏸ parked | ACP is an open standard between a frontend and a coding agent. With it, any frontend could be put on top of any agent, instead of each frontend having its own way to drive each agent. |
| Codex stops starting in T3 | ⚠ open | After a chat with Codex in both interfaces and a restart, Codex no longer starts in the second one. |
| callguard support for Codex | ⏳ waiting | callguard checks each command before an agent runs it. Codex is the one harness here it doesn't cover yet. |
| Guard settings agents can't change | ⛔ blocked | Put callguard, its policy and the hook settings into the image, owned by root. |
| iron-proxy handles the secrets | ✔ done · n/a | An existing proxy adds the real credentials outside the pod, instead of building one for switchboard now. |
| Short-lived GitHub tokens | ○ next | Each sandbox can push only to its own repositories, with tokens that expire. |
| Test credentials through iron-proxy | ▶ in progress | The proxy adds real credentials outside the sandbox. Check that every harness works through it and that nothing gets around it. |
| Reach Kubernetes and own services | ○ next | Services check the sandbox's identity and see which user owns it. |
| OpenBao for SSH certificates | ○ next | OpenBao is a secrets server that could issue SSH certificates valid for minutes. It would be one more sensitive service to run. |
| SSH login for sandboxes | ⛔ blocked | A sandbox logs in to other machines with a certificate that names it and its owner. |
| switchboard on top | ⏸ parked | switchboard, the control plane for many agent sessions, creates sandboxes for its own tasks. |
| Controller that creates sandboxes | ✔ done · successful ⚠ | Turns a short description with an owner into a sandbox, its identity, its proxy and its network rules. |
| Command line tool for sandboxes | ▶ in progress | Creates, pauses, resumes and deletes sandboxes from a terminal. Opening isn't built. |
| Track cost per workspace | ✔ done · successful | Every workspace gets its own LiteLLM key, so LiteLLM counts what it spends on paid models and can stop it at a limit. |
| Check isolation on the cluster | ✔ done · successful | Two users' sandboxes on the real cluster try to reach each other, the cluster and the internet past the proxy. Everything that should be blocked is. |
| Ways out past the proxy | ✔ fixed | A review found that a sandbox could carry data out through name lookups, and that a secret could be sent over an unencrypted connection. Both are closed. |
| Show how full the disk is | ○ next | Nobody sees that a disk is filling up until something fails. |
| Delete a sandbox with its files | ○ next | Deleting a sandbox always leaves its disk behind for 14 days. Whoever wants the room at once has to delete it separately. |
| Show and change the type | ○ next | A sandbox's type sets its CPU and memory, but the page shows neither, it can't be changed later, and a restore forgets it. |
| Stop idle sandboxes | ⛔ blocked | Sandboxes nobody uses keep their memory. They should stop by themselves and be easy to start again. |
| Survey of existing projects | ✔ done · unrated | Looked for ready-made parts for every layer, so that little has to be built. Read from source, nothing run. |
| Confirm the proposed decisions | ○ next | ADRs 0001–0006, 0008, 0009, 0011, 0013, 0015 and 0020–0026 are proposals until the owner confirms them. |
| Tests never walked the whole path | ⚠ open | The browser tests used a made-up server and made-up sign-in commands, so what confused the owner on first use was not seen before. |
| Run the tests on own machines | ○ next | GitHub's paid test minutes ran out twice and held up releases. Machines of our own would run the long tests. |
<!-- END GENERATED: plain-words -->

## Ready now

<!-- BEGIN GENERATED: ready-now -->
**cluster**

- `secrets-github`: Short-lived GitHub tokens
- `secrets-services`: Reach Kubernetes and own services
- `ops-ci-runner`: Run the tests on own machines

**local**

- `frontend-defect-deleted-page`: Deleted sandbox leaves endless spinner
- `frontend-voice`: Speak to the agents
- `frontend-sandbox-status`: Show a sandbox's real state
- `frontend-notifications`: Tell users when agents need them
- `frontend-hide-unusable`: Hide what does not apply
- `frontend-repository-input`: Forgiving repository addresses
- `frontend-session-expired`: Say when the sign-in expired
- `sandbox-faster-starts`: Sandboxes start faster
- `sandbox-own-settings`: Own settings in every sandbox
- `spawn-disk-usage`: Show how full the disk is
- `spawn-disk-cleanup`: Delete a sandbox with its files
- `spawn-sandbox-types`: Show and change the type
- `sandbox-my-setup`: Your own setup in every sandbox
- `harness-codex-second-home`: Codex stops starting in T3
- `sandbox-kata-configmap`: Kata loses names for commits

**upstream**

- `frontend-upstream-patches`: Offer our changes to Paseo

**none**

- `accounts-chatgpt-shared`: Share one ChatGPT login
<!-- END GENERATED: ready-now -->

## Running

<!-- BEGIN GENERATED: running -->
**cluster**

- `frontend-paseo-test`: Test one Paseo sandbox
- `harness-open-model-test`: Compare OpenCode and omp
- `frontend-home-test`: Test one UI for two sandboxes
- `secrets-proxy-test`: Test credentials through iron-proxy

**local**

- `spawn-cli`: Command line tool for sandboxes
- `accounts-sign-in-dialog`: Sign-in dialog instead of a terminal
- `accounts-model-selector`: Sign in at the model selector
- `accounts-switcher`: Several accounts of one provider
- `accounts-github-once`: Git accounts, GitHub and Forgejo
- `accounts-own-keys`: Own API keys for models
- `frontend-project-flow`: New project really opens a project
- `frontend-second-ui`: A second interface beside Paseo
- `frontend-paseo-fork`: A public Paseo fork without the platform
- `sandbox-basics`: Everyday work without surprises
<!-- END GENERATED: running -->

## Built, waiting

<!-- BEGIN GENERATED: built-waiting -->
**a review and release of callguard pull request 1**

- `guard-codex-adapter`: callguard support for Codex

**a second user**

- `frontend-gateway`: Sign in and reach the UI

**a try in Firefox and Safari**

- `frontend-content-policy`: Stop leaks through the browser
<!-- END GENERATED: built-waiting -->

## Waiting on the owner

<!-- BEGIN GENERATED: waiting-on-owner -->
- `ops-accept-design`: Confirm the proposed decisions
- `frontend-choice`: Choose the frontend
- `harness-open-model-choice`: Choose the open-model harness
- `frontend-browser-first`: Browser before native apps
- `secrets-ssh-issuer`: OpenBao for SSH certificates
- `frontend-api-key-door`: A door without the sign-in
<!-- END GENERATED: waiting-on-owner -->

## Timeline

<!-- BEGIN GENERATED: timeline -->
[The timeline](roadmap/timeline.md) shows every dated node as a bar from its start to its end.

Generated on 2027-01-01.
<!-- END GENERATED: timeline -->

## Done, by month

<!-- BEGIN GENERATED: done-by-month -->
<details><summary><b>Dec 2026</b>: 52 done, 1 abandoned</summary>

- `accounts-per-sandbox`: One sign-in for each sandbox (✔ done · unrated). Each user signs in to Claude and ChatGPT inside every sandbox, and the login stays there. With one sandbox per project this means signing in again for each project.
- `frontend-home-server`: A home server for each user (✔ done · successful). Each user gets their own Paseo server that lists only their workspaces, on a private network.
  - Home server designed and built (2026-12-22)
  - ADR 0019 accepted (2026-12-22)
- `frontend-one-platform`: One platform with one sign-in (✔ done · n/a). Chats, sandboxes, costs and later API keys sit behind one address and one sign-in, with Paseo as the page. There is no second portal.
  - One platform planned (2026-12-22)
  - ADRs 0016 to 0018 accepted (2026-12-22)
- `frontend-openagents`: OpenAgents as the frontend (✖ dead end). Its license now excludes Claude, and its main product is its own agent.
- `frontend-plugin-patch`: Block plugins that come from sandboxes (✔ done · successful). An agent can change a plugin after the user approved it once, and the new code then runs in the user's browser. A small change to Paseo's web app would accept plugins only from the user's own home server.
  - Plugin test and patch (2026-12-23)
  - Our Paseo build published, later built faster (2026-12-23)
- `ops-cluster-access`: Give access to a test namespace (✔ done · n/a). One namespace and one limited account, so that the tests can run on the cluster.
- `ops-name`: Name the project (✔ done · n/a). kube-agent-workspaces, a plain name in line with the owner's kube-webtop-workspaces.
- `ops-survey`: Survey of existing projects (✔ done · unrated). Looked for ready-made parts for every layer, so that little has to be built. Read from source, nothing run.
  - Design, decisions, roadmap and first tests (2026-12-22)
- `sandbox-gvisor-build`: Build and roll out patched gVisor (✔ done · successful). The cluster's own gVisor release plus this one fix, built as the same kind of archive that the workers already download.
  - Published build recorded (2026-12-22)
  - Parallel test passes on the cluster (2026-12-22)
- `sandbox-harness-test`: Test the harnesses in gVisor (✔ done · successful). Every harness runs, once a seccomp profile is left out of the pod. The parallel failures seen here are fixed by the patched gVisor.
  - Harness versions and the Paseo preference recorded (2026-12-22)
- `sandbox-image`: Workspace container image (✔ done · unrated). One image with the harnesses and the frontend's server at fixed versions. The ACP adapters and callguard are not in it yet.
  - Image with pinned harnesses (2026-12-22)
  - Private images can be pulled (2026-12-22)
  - Tests and publishing on GitHub (2026-12-22)
  - Works on CPUs without AVX2 (2026-12-22)
  - Pull request 1 merged (2026-12-22)
- `sandbox-namespace`: Namespace for long-lived workspaces (✔ done · unrated). A place in the cluster where agent pods may keep a volume, with its own outbound network rules.
- `sandbox-patch-gvisor`: Patch gVisor on the workers (✔ done · n/a). A pending upstream change fixes the failures of parallel Codex commands. The owner decided to run it before its release.
- `secrets-proxy-choice`: iron-proxy handles the secrets (✔ done · n/a). An existing proxy adds the real credentials outside the pod, instead of building one for switchboard now.
- `secrets-vendor-traffic`: Keep Claude and ChatGPT traffic encrypted (✔ done · n/a). The proxy opens all traffic or none. A second proxy that only checks host names would leave this traffic closed.
- `spawn-chart`: Helm chart (✔ done · unrated). Installs the gateway and the controller.
  - Chart and controller image (2026-12-22)
  - Chart published as an OCI artifact (2026-12-22)
  - Installation values kept out of the repository (2026-12-23)
- `spawn-controller`: Controller that creates sandboxes (✔ done · successful). Turns a short description with an owner into a sandbox, its identity, its proxy and its network rules.
  - Resource and controller (2026-12-22)
  - End-to-end check (2026-12-22)
  - Merged (2026-12-22)
- `spawn-cost-test`: Test LiteLLM keys and budgets (✔ done · mixed). LiteLLM is the server that would hold the paid model keys and count costs. It counts the agents' calls and stops at a limit, but only with locked-down keys, a fixed address for every model and a filter for request fields.
  - Runs with a fake provider (2026-12-22)
- `frontend-plugin`: Manage sandboxes and costs (✔ done · unrated). One page in Paseo where users create, open, stop and delete their sandboxes and see what their models cost.
  - Plugin built (2026-12-23)
  - Welcome dialog closed in the tests (2026-12-23)
  - Pull request 5 merged (2026-12-23)
- `secrets-proxy`: One proxy for each sandbox (✔ done · successful). Every sandbox has its own identity and its own proxy that holds its credentials.
  - Wait 10 minutes for a slow model (2026-12-23)
- `spawn-cluster-test`: Check isolation on the cluster (✔ done · successful). Two users' sandboxes on the real cluster try to reach each other, the cluster and the internet past the proxy. Everything that should be blocked is.
  - Isolation and life cycle pass (2026-12-22)
  - Passes without DNS (2026-12-23)
  - Costs and isolation with the gateway on (2026-12-23)
- `spawn-cost`: Track cost per workspace (✔ done · successful). Every workspace gets its own LiteLLM key, so LiteLLM counts what it spends on paid models and can stop it at a limit.
  - Planned with LiteLLM (2026-12-22)
  - Keys, budgets and the request filter (2026-12-22)
  - Pull request 3 merged (2026-12-22)
- `spawn-defect-leaks`: Ways out past the proxy (✔ fixed). A review found that a sandbox could carry data out through name lookups, and that a secret could be sent over an unencrypted connection. Both are closed.
  - Fixes from the review (2026-12-23)
  - Docs match what is built (2026-12-23)
  - Pull request 4 merged (2026-12-23)
- `spawn-delete-disks`: Delete disks of deleted sandboxes (✔ done · unrated). A deleted sandbox keeps its disk. Its user can now delete that disk, without the web-facing part getting any rights on disks.
  - Users delete kept disks (2026-12-23)
- `accounts-dialog-decision`: Read the sign-in command's output (✔ done · n/a). The page may read what the vendor's sign-in command prints and type the code into it, so that users see a dialog instead of a terminal.
- `accounts-login-buttons`: Sign-in buttons in the page (✔ done · unrated). A button on the sandbox starts the vendor's own sign-in command in a visible terminal, so nobody has to type a command.
  - Sign-in for Claude and Codex (2026-12-23)
  - Page is loaded again to show the terminal (2026-12-23)
  - Pull request 6 merged (2026-12-23)
- `accounts-per-user-decision`: Accounts belong to the user (✔ done · n/a). A user signs in to an account once and all their sandboxes can use it. Several accounts of one provider are possible, and signing in again always is.
- `frontend-defect-browser-leaks`: Sandbox content could leak data (✔ fixed). Outside images and HTML previews from a sandbox could carry data out through the user's browser, and terminal output could read the clipboard. Both are closed.
- `frontend-defect-first-use`: First use got the owner lost (✔ fixed). "Workspace" meant two things, new projects landed on a server without agents, and deleting a sandbox left a broken project behind.
- `frontend-preview-domain`: Preview address is a setting (✔ done · n/a). Web apps from a sandbox get a subdomain each to start with. A domain of their own, which keeps them further away from the user's sign-ins, can be set instead.
- `frontend-sandbox-first`: Start a project with its sandbox (✔ done · unrated). A project is created together with its isolated machine, and nothing can be put where no agent can run.
  - Renamed to sandbox (2026-12-23)
  - No question before our own plugin runs (2026-12-23)
  - No work on the home server (2026-12-23)
  - Name from the repository, calmer card (2026-12-24)
  - Browser tests made faster and steadier (2026-12-24)
  - Pull requests 7 to 10 merged together (2026-12-24)
- `ops-usability-audit`: Search for what else annoys (✔ done · unrated). A walk through code and test pictures for everything else that would bother a user. It found about twenty points; all are on this roadmap.
- `spawn-defect-limits-upgrade`: Limits broke an existing installation (✔ fixed). Switching the limits per user on in an installation that already ran made the upgrade fail. The chart is fixed.
  - Chart fixed (2026-12-24)
- `spawn-defect-shared-names`: Users shared one set of names (✔ fixed). A sandbox name could be used once by all users together, and a kept disk blocked it for everybody. Each user now has their own names.
  - Names per user (2026-12-24)
- `spawn-restore-disks`: Restore a deleted sandbox (✔ done · unrated). A new sandbox can take over the disk of a deleted one, so its files come back.
  - Restore, also in the page (2026-12-24)
  - A disk being restored can not be deleted (2026-12-24)
  - Merges of the renamed page (2026-12-23)
- `spawn-user-limits`: Limits for each user (✔ done · unrated). An administrator can limit how many sandboxes and how much disk each user gets, and which groups may use a type or an access right.
  - Withdrawn access rights stay visible (2026-12-24)
- `accounts-any-model`: Any model in any agent (✔ done · unrated). Claude Code and Codex can use the same models as OpenCode, for example DeepSeek. LiteLLM translates between the formats and counts the costs.
- `frontend-defect-tied-projects`: A project always makes a sandbox (✔ fixed). New project always made a new sandbox, and no sandbox could be made without a project. The user wants to make each on its own.
- `frontend-project-first`: Projects first, sandboxes behind them (✔ done · unrated). A new project is there at once, and its sandbox starts behind it. Deleting the last project of a sandbox deletes the sandbox, which can be restored.
- `frontend-projects-apart`: Projects and sandboxes made independently (✔ done · unrated). A project can be made in any sandbox or a new one, and a sandbox without a project.
- `frontend-selector-original`: Model selector as in the original (✔ done · unrated). The model selector behaves as in the original Paseo again, accounts move into its settings, and Sandboxes moves to the bottom of the sidebar.
- `accounts-github`: Sign in to GitHub (✔ done · unrated). After a GitHub sign-in in the sandbox, private repositories are cloned and agents can push.
  - Only GitHub repositories lead to the GitHub sign-in (2026-12-24)
- `frontend-first-use-fixes`: What the first use of projects showed (✔ done · unrated). A project gets a new sandbox by default, all buttons look alike, and an error is a sentence.
- `frontend-one-remove-dialog`: One dialog to remove a project (✔ done · unrated). Removing asks once and can delete the sandbox too, Paseo names its Hosts menu Sandboxes here, and a full cluster is explained in plain words.
- `spawn-kept-disks-expire`: Kept disks go after 14 days (✔ done · unrated). The disk of a deleted sandbox can be restored for 14 days and is then deleted for good.
- `accounts-full-requests`: Claude Code gets all its features (✔ done · unrated). The gateway lets through what current Claude Code sends, so that auto mode is checked at the vendor and web search works.
- `accounts-live`: Accounts without a restart (✔ done · unrated). A new, changed or removed account counts in running sandboxes within seconds, and running answers go on.
- `frontend-honest-signins`: The interface says sign-ins truly (✔ done · unrated). The model selector lists only sign-ins that exist, and a missing one is a sentence with a button instead of an error.
- `frontend-one-look`: The same name and icon everywhere (✔ done · unrated). An agent looks the same in tabs, sidebar and settings, and a sandbox is not named where it repeats the project.
- `frontend-settings-each-agent-once`: Settings list each agent once (✔ done · unrated). An account no longer stands as a provider of its own in the settings of a sandbox.
- `frontend-true-states`: Only show what is so (✔ done · unrated). A stopped sandbox says so and can be started from the chat, and a new tab keeps the chosen account.
- `frontend-projects-platform-job`: Projects are made without a browser (✔ done · unrated). One request makes a sandbox with its project and goes on when the browser is closed, and both interfaces show the same projects.
- `frontend-second-ui-pages`: The second interface manages sandboxes and accounts (✔ done · unrated). Sandboxes, accounts and new projects can be managed in the interface built from T3 Code too.

</details>

<details><summary><b>Nov 2026</b>: 1 done</summary>

- `sandbox-loopback-bug`: Codex sandbox failed in gVisor (✔ fixed). gVisor set up new networks differently from Linux, which stopped Codex's command sandbox. Fixed upstream and in the cluster's release.

</details>
<!-- END GENERATED: done-by-month -->

## Tracks

<!-- BEGIN GENERATED: tracks -->
Each track has its own page with its tree, node table and per-node details.

- [sandbox - sandbox](roadmap/tracks/sandbox.md): 14 nodes (6 done, 2 in progress, 4 next, 2 parked)
- [frontend - frontend](roadmap/tracks/frontend.md): 47 nodes (20 done, 8 in progress, 10 next, 5 blocked, 3 parked, 1 abandoned)
- [accounts - accounts](roadmap/tracks/accounts.md): 15 nodes (8 done, 5 in progress, 1 next, 1 blocked)
- [harness - harnesses](roadmap/tracks/harness.md): 4 nodes (1 in progress, 1 next, 1 blocked, 1 parked)
- [guard - guard](roadmap/tracks/guard.md): 2 nodes (1 in progress, 1 blocked)
- [secrets - secrets](roadmap/tracks/secrets.md): 8 nodes (3 done, 1 in progress, 3 next, 1 blocked)
- [spawn - spawning](roadmap/tracks/spawn.md): 18 nodes (12 done, 1 in progress, 3 next, 1 blocked, 1 parked)
- [ops - project](roadmap/tracks/ops.md): 7 nodes (4 done, 1 in progress, 2 next)
<!-- END GENERATED: tracks -->
