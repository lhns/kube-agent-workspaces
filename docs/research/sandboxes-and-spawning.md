# Sandboxes and spawning

Every layer exists somewhere. What was not found is a maintained, neutral project that takes a harness and a repository and returns a connectable agent in an agent-sandbox pod.

## 1. agent-sandbox

[kubernetes-sigs/agent-sandbox](https://github.com/kubernetes-sigs/agent-sandbox), v1.0.15 ([S]).

| Kind | Purpose |
| --- | --- |
| `Sandbox` | one stateful pod with a stable identity |
| `SandboxTemplate`, `SandboxWarmPool` | reusable pod definitions and optional pre-started pods |
| `SandboxClaim` | requests a sandbox from a warm pool |

- `operatingMode: Suspended` deletes the pod and keeps its volumes. Processes don't survive. Memory snapshots are only for GKE.
- A `Sandbox` can carry any pod spec, including an existing PVC. A claim can only name a pool.
- SDKs exist for Python, Go and TypeScript. The Go client works with claims, and its `Close()` deletes the claim.
- `sandboxd` can run commands in the pod, but it kills them when the client disconnects. The session server must therefore be the container's entrypoint.
- The optional router passes HTTP and WebSocket through. By default it allows everyone, and it strips the `Authorization` header. It is not installed in the cluster.
- There are examples for Claude Code, but none for ACP. The maintainers want credential handling to stay outside the project (#1045).

## 2. Servers inside the pod

| Project | Assessment |
| --- | --- |
| Paseo daemon, T3 Code server | full session servers with their own UI; see [frontends](frontends.md) |
| [Rivet sandbox-agent](https://github.com/rivet-dev/agents) | ACP messages over its own HTTP paths, several agents per process; persistence is in its client SDK |
| [OpenHands agent-server](https://github.com/OpenHands/software-agent-sdk) | runs ACP agents and has an agent-sandbox workspace, but its own API |
| hydra-acp | ACP over WebSocket with replay and several clients; experimental |
| [acp-web-proxy](https://github.com/comtihon/acp-web-proxy) | closest ACP bridge design, with replay; one client, about ten weeks old, one star |
| stdio-to-ws | minimal bridge, no documented login or replay |
| coder/agentapi | archived, avoid |

These bridges become relevant if ACP over the network turns into a requirement.

## 3. Platforms

Built on agent-sandbox, or able to use it:

| Project | Assessment |
| --- | --- |
| [OpenShell](https://github.com/ai-openshell/openshell) | spawn API, secret injection and network policy; needs Landlock ([gVisor](gvisor-and-codex.md#landlock)) |
| [OpenSandbox](https://github.com/opensandbox-group/OpenSandbox) | lifecycle API with an agent-sandbox backend and a credential vault; no harness start. No warm pools on this backend, and one egress mode rejects gVisor |
| AgentConnect | closest architecture, with ACP to harnesses in claimed pods; a full platform, with provider keys in the sandbox |
| OpenMA | claims plus an ACP harness, but the control-plane adapter is missing |
| Yard | HTTP spawn API; no real agent run end to end yet, by its own account |
| Netclode | own protocol, last commit in August |

With their own pods:

- **Kelos** (v0.67): tasks and sessions as Kubernetes resources, a web client, suspension when idle, and Claude and Codex logins with a Codex refresher. The strongest ready-made alternative if its own way of working is acceptable.
- **tiny**: real CLIs in pods, with Claude's credential kept in a proxy ([C]).
- Not a fit: kagent (see [kagent.md](kagent.md), 30 December 2026), Ambient Code (archived), Coder (its ACP support makes Coder the client).

## 4. What is left to build

Written before the build. The image, the namespace and a controller with a `Workspace` resource (ADR 0007), not a library, exist now.

1. One image with the harnesses and the session server.
2. A namespace with an egress policy.
3. A small library and CLI around the `Sandbox` API; see the [spawn contract](../design.md#spawn-contract).

Harder problems to leave alone for now: waking a sandbox when traffic arrives, ACP reconnects with replay, and handling both subscriptions in one proxy.
