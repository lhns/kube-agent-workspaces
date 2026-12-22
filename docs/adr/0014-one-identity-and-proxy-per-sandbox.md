# 0014 One identity and one proxy per sandbox

Status: Proposed (2026-12-22)

## Context

What an agent can reach must depend on its sandbox's identity alone. Agents run arbitrary code, so a token in the pod can be stolen. iron-proxy can serve many tenants, but then needs a token issuer and a control service of our own.

## Decision

Each sandbox gets its own ServiceAccount and its own iron-proxy outside the sandbox. The ServiceAccount token and the credentials are mounted only in the proxy. Network rules bind the sandbox to its proxy. Its grants are what was requested, limited to what the owner's groups allow.

## Consequences

- Deleting the proxy ends access at once.
- Services of our own check the identity with a TokenReview.
- Every proxy's log belongs to one sandbox and so to one owner.
- A proxy needs about 10 to 20 MiB ([results](../test-results.md)), so one per sandbox is affordable.
- An agent can still misuse what it was granted while it runs.
