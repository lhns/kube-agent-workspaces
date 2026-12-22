# 0003 One session server per pod

Status: Proposed (2026-12-22)

## Context

A frontend needs access to files, git, terminals and harness processes. A central server could reach pods through `kubectl exec`, but the session would end with the connection, ACP has no replay, and frontends would see the pod as a generic ACP agent.

## Decision

Each workspace runs one session server as its entrypoint. The image contract calls it the session server and never names the product.

## Consequences

- Sessions keep running when the client disconnects.
- The frontend can be replaced by changing the image.
- Every workspace pays the memory for a server.
