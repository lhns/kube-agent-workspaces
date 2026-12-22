# 0010 iron-proxy for all other secrets

Status: Accepted (2026-12-22)

## Context

GitHub tokens and API keys should never be in the pod. switchboard plans its own gate (`sb-gate`), and several injecting proxies already exist. iron-proxy is Apache-2.0, has a Helm chart, an allowlist and WebSocket support.

## Decision

Use iron-proxy outside the pods. Workspaces get placeholder tokens. Build `sb-gate` only if iron-proxy falls short.

## Consequences

- The network policy must force traffic through the proxy; proxy variables alone enforce nothing.
- The agent can still use a credential through the proxy, so tokens stay narrow.
- One iron-proxy instance either opens all TLS traffic or none (`tls.mode`). Subscription traffic is therefore decrypted in the proxy too, unless it takes a separate path.
- GitHub App tokens were not confirmed as built in. iron-proxy can re-read a secret file, so a small job can supply them.
- Research: [secrets](../research/secrets.md).
