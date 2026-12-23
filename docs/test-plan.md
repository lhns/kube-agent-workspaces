# Test plan

The commands behind [part 1 of the plan](plan.md#part-1-tests), in order. If test A fails, the choice of sandbox changes before anything is built.

The [results](test-results.md) show what has been run. Manifests are in [`test/manifests`](../test/manifests). Everything runs in the namespace `agent-test`; [`access.yaml`](../test/manifests/access.yaml) creates it with an account that can't reach anything else.

## Test A: harnesses in gVisor

Question: do the harnesses work in the locked-down pod, and does Codex's own sandbox work inside gVisor?

The pod uses the same settings as `gvisor-default` (uid 65534, all capabilities dropped, `emptyDir`), but without its seccomp profile and with a Node image and more memory. 

```sh
kubectl apply -f test/manifests/a-harness-probe.yaml
kubectl -n agent-test wait --for=condition=Ready pod/harness-probe --timeout=5m
kubectl -n agent-test exec -it harness-probe -- bash
```

Inside the pod:

```sh
dmesg | head -n 3                     # gVisor's banner
npm config set prefix "$HOME/npm"
export PATH="$HOME/npm/bin:$PATH"
npm install -g @anthropic-ai/claude-code @openai/codex @opencode/cli
```

Install omp as well, using its [installation instructions](https://github.com/can1357/oh-my-pi).

### A1. The harnesses start

```sh
claude --version; codex --version; opencode --version; omp --version
```

### A2. Codex's sandbox works

No login is needed.

```sh
codex sandbox -P :workspace -- sh -c 'echo ok > probe.txt && cat probe.txt'
codex sandbox -P :workspace -- sh -c 'echo bad > /etc/probe'     # must fail
```

`loopback: Failed RTM_NEWADDR` on the first command means the known bug isn't fixed on this node. Any other bubblewrap error is new.

### A3. Codex's sandbox works in parallel

```sh
fail=0; pids=""
for i in $(seq 1 32); do codex sandbox -P :workspace -- true 2>>err.log & pids="$pids $!"; done
for p in $pids; do wait "$p" || fail=$((fail+1)); done
echo "failed: $fail of 32"; sort err.log | uniq -c
```

Some failures with `RTM_NEWADDR` are expected until [PR 17815](https://github.com/gvisor/gvisor/pull/17815) is in the build. Real use starts far fewer at once.

### A4. The logins work

```sh
codex login --device-auth
claude            # sign in, then ask for one small file edit
```

Then let Codex make one small file edit too.

### Result

| Outcome | Next step |
| --- | --- |
| all pass | test B |
| only A3 fails | test B, and decide between retrying and a patched `runsc` |
| A2 fails | look at the bubblewrap error; it may be fixable in gVisor |
| A1 or A4 fails | find out why before going on |

Clean up with `kubectl -n agent-test delete pod harness-probe`. This also deletes the logins stored in the pod.

## Test B: a frontend in a pod

Question: does a session server in a pod give a usable frontend, and do sessions survive the pod?

Under pv-reaper, deleting the PVC keeps the underlying volume, so remove that by hand afterwards.

The pod uses Paseo's own image. The harnesses are installed onto the volume, so no registry is needed:

```sh
kubectl apply -f test/manifests/b-paseo.yaml
kubectl -n agent-test exec ws-test -- npm install -g @anthropic-ai/claude-code @openai/codex @opencode/cli
kubectl apply -f test/manifests/c-home.yaml
kubectl -n agent-test port-forward pod/door 16767:6767
```

The UI is then at `http://localhost:16767`, served by the home server of test C. `kubectl port-forward` doesn't reach into gVisor pods, hence the relay pod `door`.

Log in to each harness once with `kubectl exec`, then open the UI.

| Check | Pass when |
| --- | --- |
| B1 | one thread each works in Claude Code, Codex and OpenCode |
| B2 | a permission prompt appears in the app and the answer takes effect |
| B3 | a question from the agent appears and can be answered |
| B4 | a subagent's work is visible |
| B5 | closing the app doesn't stop a running turn |
| B6 | after deleting the pod, it returns and all three sessions resume |
| B7 | `claude --resume` and `codex resume` in the pod show the same sessions |
| B8 | suspending and resuming the `Sandbox` keeps everything |
| B9 | memory use with three active sessions is known |
| B10 | the same small task, on the same open model, done once in OpenCode and once in omp |

For B8:

```sh
kubectl -n agent-test patch sandbox ws-test --type merge -p '{"spec":{"operatingMode":"Suspended"}}'
kubectl -n agent-test patch sandbox ws-test --type merge -p '{"spec":{"operatingMode":"Running"}}'
```

Only if Paseo fails, repeat B1 to B9 with T3 Code: `t3 serve --host 0.0.0.0`, port 3773, `T3CODE_HOME` on the volume, and pairing from inside the pod.

Also note how each one feels to use. That matters as much as the checklist.

## Test C: one home server, two sandboxes

Question: does one Paseo UI work for several sandboxes, without a login or pairing for each?

Setup: one Paseo pod without harnesses as the home server, joined to the vnet `sessions` with direction `both`, and two sandboxes joined with `ingress`. The relay is off everywhere. Paseo has no password, so only the vnet protects the sandboxes. Each sandbox gets a fixed `PASEO_SERVER_ID`.

| Check | Pass when |
| --- | --- |
| C1 | both sandboxes appear in the UI after being added on the home server only |
| C2 | chat, terminal and file download work through the home server |
| C3 | a suspended sandbox shows as offline, and works again after it resumes |
| C4 | a deleted sandbox can be removed from the list, and how is written down |
| C5 | a plugin installed in a sandbox doesn't run in the UI, or can be switched off for sandboxes |
| C6 | a sandbox can't connect to the other sandbox or to the home server |
| C7 | the headers arriving at a sandbox are written down, sent once with a fake cookie |
| C8 | memory use of an idle home server is known |

## Test D: iron-proxy

Question: can a sandbox use credentials it never holds, and only its own?

Setup: sandboxes a and b, both labelled `agent-test/egress: proxy-only`, each with its own iron-proxy on the vnet `proxy-a` or `proxy-b`. The credentials are throwaway test values.

| Check | Pass when |
| --- | --- |
| D1 | an echo service receives the real test value, while the pod holds only a placeholder |
| D2 | Claude Code, Codex, OpenCode and omp each complete a model call through the proxy |
| D3 | a request around the proxy, or to a host that isn't allowed, fails |
| D4 | sandbox a can't reach proxy b |
| D5 | after deleting proxy a, sandbox a has no access |
| D6 | Codex's WebSocket connection works through the proxy |
| D7 | vendor traffic can take a second proxy that doesn't open it |
| D8 | memory use of one proxy, idle and during a session, is known |
