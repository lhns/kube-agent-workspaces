# Test results

Run on 2026-12-22. Tests A to D ran in the namespace `agent-test`, on `kube-worker-02`, with gVisor, and are described in the [test plan](test-plan.md). Test E ran on the installed chart.

## Test A: harnesses in gVisor

Test A passes: all four harnesses start in gVisor, and Claude Code and Codex work there with subscription logins.

| Check | Result |
| --- | --- |
| A1 | pass: Claude Code 2.1.354, Codex 0.179.0, OpenCode 1.19.6 and 2.6.6, omp 19.8.8 start |
| A2 | pass, but only without the `RuntimeDefault` seccomp profile |
| A3 | official gVisor: parallel commands fail at random. **Patched gVisor: pass**, see below |
| A4 | Claude Code: pass, signed in with a Max plan from inside the pod. Codex: pass, signed in with a ChatGPT account |

**Seccomp.** With `seccompProfile: RuntimeDefault`, Codex stops with `bwrap: No permissions to create a new namespace`. The same pod without the profile works, with user ID 1000 and with 65534. The profile is therefore left out of the pods here. `SandboxTemplate gvisor-default` in k0s-flux sets it, so Codex's sandbox can't work there.

Without the profile, Codex's sandbox can write in its workspace, can't write outside it and has no network.

**Parallel commands.** Every failure is `bwrap: loopback: Failed RTM_NEWADDR: No child process`, the bug that gVisor PR 17815 fixes.

| Started at once | Failed |
| --- | --- |
| 1 | 0 of 60 |
| 2 | 6 of 80 |
| 4 | 21 of 160 |
| 8 | 37 of 256 |
| 32 | 28 of 256 |

**With the patched gVisor** (`release-20261207.4-3-gfc82bf246a8f`, on all workers since 22 December). `test/a3-parallel.sh`, 752 sandboxes per row, 2 to 32 at once:

| Pod | Failed |
| --- | --- |
| started before the update, kube-worker-02 | 127 |
| new, kube-worker-02 | 0 |
| new, kube-worker-03 | 0 |
| new, kube-worker-04 | 0 |

On three patched workers, 0 of 2256 parallel sandboxes failed. The fourth worker is the GPU node, whose taint keeps other pods away on purpose, so it wasn't tested. Pods that ran before the update keep the old version until they are restarted. The first table was counted with bash's `wait -n`, which can count a finished job as failed, so its numbers may be somewhat too high; the new script records each exit code.

**CPUs without AVX2.** kube-worker-04 and the GPU node lack it. All four agents and Paseo work on kube-worker-04 with our workspace image, each with a real request (`test/no-avx2.sh`). OpenCode 2.6.6 publishes a normal and a baseline build for Linux, but they are the same file; the image takes the baseline build in case that changes.

## Test B: one Paseo sandbox

| Check | Result |
| --- | --- |
| Start | pass: Paseo 0.22.2 runs as uid 1000 with a 5 GiB volume and finds Claude Code, Codex and OpenCode |
| B1 | pass: chats started through Paseo work for Claude Code, Codex, OpenCode and omp |
| B10 | a tie on correctness, see below |
| B2 | Claude Code: pass, the prompt appeared in the UI through the home server, and the file was written after the owner allowed it |
| B6 | Claude Code and Codex: pass. After deleting the pod it was ready again in 15 s with files, server ID and logins intact. Both chats continued and remembered what they had done, and the home server reconnected by itself |
| B8 | partly: the same after suspend and resume, in 22 s |
| B9 | partly: about 300 to 400 MiB without sessions, about 1.2 GiB with two Claude chats and one Claude terminal, about 1.7 GiB with two Codex chats added |
| Others | open: need the owner's logins |

- Started through Paseo without any configuration, Codex ran read-only and couldn't write in the workspace. `sandbox_mode = "workspace-write"` in its `config.toml` fixes that, and writes outside the workspace still fail. The image needs this setting.
- A second Claude account can be used in the same sandbox: with another `CLAUDE_CONFIG_DIR`, Claude Code has its own login state. The matching Paseo provider entry is untested.
- The npm package `opencode-ai` is still version 1. Version 2, which has the current `/goal`, is `@opencode/cli`.
- The three harnesses take 1.8 GB, so they belong in the image and not on the volume.
- By default, Paseo downloads a speech model and loads several plugins, for example `tailscale-funnel`. Both should be off in the image.
- omp 19.8.8 was installed with its official script after the owner approved it, and is switched on in Paseo's settings, where it's off by default.

**OpenCode or omp (B10).** Two runs each, all four at the same time, in Paseo, on DeepSeek V4 Pro, with OpenCode 2.6.6 and omp 19.8.8. The [task](../test/compare/task/SPEC.md) was a small cron function; 31 [hidden tests](../test/compare/hidden/hidden.test.js) checked it afterwards.

| Run | Hidden tests | Time | Output tokens | Cost reported by Paseo |
| --- | --- | --- | --- | --- |
| OpenCode 1 | 31 of 31 | 8:04 | 5,567 | $0.10 |
| OpenCode 2 | 31 of 31 | 5:00 | 3,803 | $0.07 |
| omp 1 | 31 of 31 | 6:10 | 27,473 | $0.21 |
| omp 2 | 31 of 31 | 5:08 | 22,275 | $0.13 |

- The task was too easy to separate them on quality, and two runs each are too few to compare speed.
- Tokens and cost aren't a fair comparison: omp ran with "high" thinking, OpenCode with its default.
- Memory (RSS) after the runs: one OpenCode server at about 660 MB for both chats; omp about 900 MB per chat plus a 670 MB worker.
- Neither asked for permission. Paseo starts omp in "Full Access" by default; it also offers "Write Approval" and "Always Ask". OpenCode offers only "Build" and "Plan" there. Prompts are untested for both.
- All four runs changed `package.json`, although only the tests were off limits: its test command didn't work on this Node version. That was a mistake in the task, now corrected.

## Test C: one home server

| Check | Result |
| --- | --- |
| C1 | pass: three sandboxes added on the home server only; the owner used one of them in the UI |
| C6 | pass: the home server reaches all sandboxes; sandboxes reach neither each other nor the home server |
| C8 | about 340 MiB shortly after start |
| C2 | partly: a chat works through the home server; terminal and file download open |
| C3 | pass: a suspended sandbox shows as offline. After resuming, one with a volume comes back by itself; one without gets a new server ID and is refused with `server_id_mismatch` |
| C4 | partly: removed on the home server with `paseo host rm`; whether the entry stays in the UI is open |
| C5 | **fail without a patch**: a plugin from a sandbox runs in the UI once approved, and changed code runs without asking again. **Pass with our patch** |
| C7 | open |

**Plugins from sandboxes (C5).** Tested with a harmless plugin in `ws-a` and an empty browser profile:

1. Installed plugins are switched off by default, so nothing is asked. The switch (`pluginsEnabled`) is in the sandbox, so an agent can turn it on.
2. The UI then asks, and nothing runs before the answer.
3. After one approval the plugin's code was changed in the sandbox. On the next page load the new code ran without a question. The approval is stored by server and plugin ID only.

Code in the UI can act as the user in every workspace. The fix is a small patch to Paseo's web app: ignore plugins from hosts reached through the home server. Its code already marks those connections as `routed`. Until it is in use, always answer "Don't allow" for a sandbox's plugin.

**With the patch** (`patches/paseo`, `test/c5-plugins.sh`, a real browser on GitHub): With the patch, the sandbox's plugin neither asks nor runs, even with an earlier approval, and the home server's own plugin still runs. The same test with the stock Paseo runs both plugins.

`kubectl port-forward` can't reach into a gVisor pod, because gVisor has its own network stack. The tests use a small relay pod without gVisor. The CLI will need another way to connect than port-forwarding.

## Test D: iron-proxy

iron-proxy 0.65.0, one per client pod, in a namespace with the network rules of `access.yaml`.

| Check | Result |
| --- | --- |
| D1 | pass, run by the owner with `test/d1-credentials.sh`: each proxy swaps only its own placeholder, and the real value appears neither in the pod nor in the proxy's log |
| D2 | pass: Claude Code, Codex, OpenCode and omp each ran a command and answered through Paseo, in a sandbox without internet access and with only a placeholder for the DeepSeek key (`test/d2-model-key.sh` gave the proxy the key) |
| D3 | pass: a host that isn't on the list and direct connections, by name and by address, all fail |
| D4 | pass: client a can't reach proxy b, by name or by address |
| D5 | pass: access works before proxy a is deleted and fails after (`test/d5-d7-proxy.sh`) |
| D6 | works, not proven in detail: Codex's log shows its WebSocket client in use during the D2 run, and no fallback |
| D7 | pass: through a second proxy in `sni-only` mode, `api.anthropic.com` and `chatgpt.com` show their public certificates, and a host that isn't on the list is refused (`test/d5-d7-proxy.sh`) |
| D8 | partly: 8 MiB idle, 20 MiB during an npm install |

**Two proxies, one sandbox (D2).** `HTTPS_PROXY` leads to the proxy that opens TLS and holds the secrets. The vendor names are in `NO_PROXY`, and `hostAliases` point them at the second proxy, which only checks host names. No harness needs settings of its own. See `ws-test` in [`b-paseo.yaml`](../test/manifests/b-paseo.yaml). Datadog, `mcp-proxy.anthropic.com` and `catalog.stencil.so` were refused without visible effect.

- One proxy per sandbox costs next to nothing, so tenancy mode isn't needed.
- The proxy's metrics port is reachable from its sandbox. It should listen on loopback only. The controller's proxies now do (`internal/render/proxy.go`).

**A service inside the cluster (22 December): works.** With one Service address cut out of `upstream_deny_cidrs`, a sandbox reached a plain-HTTP dummy through its proxy: the dummy saw the real value instead of the placeholder, and a streamed reply arrived piece by piece, both as a normal proxy request and through a tunnel. A second Service of the same dummy, on the host list but in a denied range, gave 502; the address instead of the name and the Kubernetes API gave 403. This is the way to LiteLLM ([ADR 0018](adr/0018-litellm-for-paid-models.md)).

## Test E: installed on the cluster

22 December 2026: chart `0.1.0-main.10` in `agent-workspaces`, installed by Flux, with gVisor and kube-vnet.

**E1, isolation: PASS** (`test/e1-isolation.sh`), once for workspaces of two users (71 checks) and once for two workspaces of one user (65 checks).

- A sandbox reaches its own proxy, and through it GitHub and the Claude and ChatGPT hosts. It can't reach another sandbox, any other proxy, any home server, the controller, the Kubernetes API, its node, `agent-test`, the metadata address or the internet directly.
- The proxy refuses sites that aren't listed, the first contact points of Tailscale and Cloudflare tunnels, and cluster addresses, also when the TLS host name is sent to the vendor proxy directly.
- A home server reaches the sandboxes of its own user and nothing else that was tried.
- The network policies reject connections, so a blocked one shows as "refused". That they are policies and not dead ports is shown by the allowed connections to the same sandboxes and proxies, and by `1.1.1.1:443`.

**E2, life cycle: PASS.** A workspace runs about one minute after it is created. Paused, only its volume stays; resumed, it ran again after 21 seconds with its file intact. Deleting the workspaces and users removed everything except the workspace volumes, which stay on purpose. The home server listed both workspaces of its user as online. Codex's own sandbox works inside.

**Repeated on 23 December 2026 with chart `0.1.0-main.15`: E1 PASS** (two users, 78 checks). Sandboxes no longer have DNS. Names don't resolve, and the cluster's DNS server refuses a sandbox over UDP and TCP, while a home server gets an answer; the script skips this last check when it can't read the DNS address, so it was made by hand. Without DNS, cloning from GitHub, npm, ChatGPT's site, Codex's own sandbox and the link to the home server still work.

Paseo shows omp as `error` until a model is set up, because omp doesn't start without one. That is unrelated to DNS.

**Repeated on 23 December 2026 with chart `0.1.0-main.20`, gateway and LiteLLM on: E1 PASS** (two users, 100 checks). LiteLLM is reachable only through a workspace's own proxy, Postgres not at all. The network policies let only pods of the reverse proxy's namespace reach the gateway.

**E3, model costs with a real provider: PASS.** DeepSeek, `deepseek-v4-pro`, on the same installation:
- OpenCode and omp answered through the workspace's proxy with only a placeholder for the key.
- The counted costs match DeepSeek's price list, including the off-peak price. The user's monthly total equals the workspace's.
- A workspace with a limit of $0.01 was refused after $0.0114: the last call may go over the limit.
- A call that wasn't streamed and thought for more than 30 seconds ended in 502, because the proxy waited no longer, and was charged all the same. The limit is being raised to 10 minutes.

Not covered: sign-in through the gateway in a browser, and signed-in agents.

**Files from ConfigMaps under Kata, 1 January 2027.** In one pod with the same ConfigMap mounted twice, the file of the `configMap` volume was gone after the first change, and stayed away after the second. The `projected` volume showed each change. So whatever a running sandbox is to follow is projected.
