# Secrets

Goal: the agent never holds a real credential. It gets a placeholder, and a proxy outside the sandbox puts in the real value for allowed destinations.

## 1. Recommendation

| Credential | Handling |
| --- | --- |
| Claude subscription | signed in inside the pod, on its volume |
| Codex subscription | a separate login per sandbox, on its volume |
| GitHub | GitHub App, short-lived tokens per repository, through the proxy |
| API keys, LiteLLM | through the proxy |

Proxy: **iron-proxy**, decided in [ADR 0010](../adr/0010-iron-proxy-for-other-secrets.md). Its README describes short-lived OAuth tokens but no GitHub App support. It can re-read a secret from a file, so a small job can supply those tokens.

For the subscriptions, see the policy section in [ACP and harnesses](acp-and-harnesses.md#2-subscriptions).

## 2. Options

| Project | Mechanism | Covers | Status |
| --- | --- | --- | --- |
| [OpenShell](https://github.com/ai-openshell/openshell) | separate supervisor pod, placeholders replaced after TLS interception | HTTP headers, query, path, AWS signatures; GitHub App tokens | v0.1.13, Apache-2.0, CNCF |
| [iron-proxy](https://github.com/ironsh/iron-proxy) | intercepting proxy with a Helm chart, an allowlist and an `sni-only` mode that doesn't open traffic (for the whole instance, not per host) | HTTP, WebSocket, OAuth, AWS, GCP, Postgres; reads Vault, 1Password, AWS, files ([S], README) | v0.65.0, Apache-2.0 |
| [OneCLI](https://github.com/onecli/onecli) | intercepting gateway with a Helm chart | HTTP, many OAuth apps, Postgres; human approval ([C]) | v3.5.0, Apache-2.0 |
| [Clawpatrol](https://github.com/denoland/clawpatrol) | WireGuard or Tailscale gateway | HTTP, SSH, Postgres, Kubernetes, AWS; plugins for Claude and Codex subscriptions | v0.5.16, MIT; no Kubernetes recipe found |
| [Infisical Agent Vault](https://infisical.com/docs/documentation/platform/agent-vault/overview) | central or per-agent proxy | HTTP/1.1, databases, SSH; WebSockets fail | old open-source repository deprecated |
| [kloak](https://github.com/spinningfactory/kloak) | eBPF on the node | OpenSSL, BoringSSL, Go; not listed for Codex's TLS library | v0.3.0, AGPL |
| [Docker Sandboxes](https://docs.docker.com/sandboxes/) | proxy on the host plus a microVM | HTTP, registries, SSH agent, OAuth | proprietary, local use free |

### OpenShell

It's the most complete option: it creates the sandbox, supervisor and network policy, and holds the agent back until the boundary is in place. It doesn't fit today because it needs Landlock, uses its own sandboxes instead of existing templates, and [closed Claude subscription login as not planned](https://github.com/ai-openshell/openshell/issues/3331). A proxy that can be used on its own is listed as future work.

### Docker Sandboxes, for local use

It works on Windows 11, keeps Claude and Codex logins on the host, and documents a T3 Code integration. It's a useful alternative to running the image under plain Docker, at the price of a proprietary dependency.

## 3. Subscriptions behind a proxy

Technically possible, but not planned for version 1:

- **Claude:** `claude setup-token` creates a one-year token for `CLAUDE_CODE_OAUTH_TOKEN`. Claude Code honours `HTTPS_PROXY` and `NODE_EXTRA_CA_CERTS`. A placeholder reportedly works with `claude -p`, while an older comment says the interactive UI still asked for a login ([C]).
- **Codex:** supports `CODEX_CA_CERTIFICATE` and uses WebSockets. OpenShell contains a working example with refresh on the gateway. A pod with an opaque placeholder may try to refresh by itself after eight days ([I]).
- **Policy:** Anthropic doesn't address a personal proxy explicitly.

## 4. Limits

- The agent can still *use* a credential through the proxy. Tokens need narrow permissions either way.
- Every allowed host is a way out. With GitHub allowed, an agent can push to a repository it doesn't belong to, unless paths are restricted.
- Secrets returned in a response reach the agent unless the proxy masks them.
- Programs that pin certificates or use client certificates can't be intercepted.
- Setting `HTTPS_PROXY` isn't enforcement. The network policy must allow only DNS and the proxy, plus the vendor hosts the subscriptions need. A plain NetworkPolicy can't match host names, so those hosts need a path that filters by name. iron-proxy can do that without opening the traffic only in a separate `sni-only` instance, because the mode applies to a whole instance.
- DNS itself can carry data out.

## 5. Avoid

- One Codex `auth.json` copied into several pods.
- Proxy variables without a matching network policy.
- Writing an intercepting proxy from scratch without a clear gap in the existing ones.
