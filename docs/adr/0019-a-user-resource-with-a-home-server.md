# 0019 A `User` resource with a home server

Status: Proposed (2026-12-22)

## Context

[0017](0017-one-front-door-and-one-api.md) makes the gateway the only entrance. Each user needs a Paseo server that lists only their workspaces, a private network to them, and later a budget. Something has to own these.

## Decision

A second resource, `User`, `workspaces.lhns.github.io/v1alpha1`. `spec.name` is the name from Authelia, immutable. The object's name is at most 20 readable characters of it plus 8 of its hash, short enough for kube-vnet's pod label. The gateway creates it at the first sign-in; the controller creates for it:

- a **home server** `home-<user>`: Deployment, Service and a small volume. It runs our Paseo build with the plugin patch, no harness and no secret. It reaches only this user's workspaces and has no internet access. The user controls it through Paseo's terminal, so it is treated like a sandbox: gVisor, no ServiceAccount token, resource limits.
- a **network** `home-<user>`. The user's workspaces join it with `ingress`, the home server with `egress`. This replaces the shared network `sessions`. The gateway reaches all home servers through the network `gateway`.
- a **ConfigMap** with the user's workspaces: name, server ID and address. A small process in the home server compares it with `paseo host ls` and adds or removes entries. It touches only entries it marked itself.

Workspaces don't belong to the `User` object. Deleting it removes the home server and its network, never a workspace; while the user still has workspaces, the controller creates it again.

A workspace whose owner has no `User` object gets one from the controller, so `kaw` works without a sign-in.

The gateway serves three things under one host name: `/.kaw/api/v1/` (the [user API](../user-api.md)), health checks on another port, and everything else from the user's home server. Before it forwards a request, it removes every `Cookie`, `Authorization` and `Remote-*` header. It accepts login headers only from the configured proxy addresses.

## Checked in Paseo 0.22.2

- Its server needs no `Cookie` or `Authorization` header unless a daemon password is set, so the gateway can remove both.
- It returns file content only from `/api/files/download`, always as an attachment. The gateway adds `X-Content-Type-Options: nosniff`. Content the web UI itself renders (previews, Markdown) hasn't been checked; that must happen before several users share the gateway.
- It refuses unknown host names, so the home server must be told the public one.

## Consequences

- The home server needs no Kubernetes credential, and neither does anything a user can run in it.
- A user can open a terminal in their home server. It holds only their own chat list.
- Losing the home server's volume loses UI settings, not chats; those are in the workspaces.
- Budgets per user get a natural place later: `spec.budget` on `User`.
- Users who leave the group are refused at the gateway. Stopping their workspaces needs an LDAP check, as in kube-webtop-workspaces, and comes later.
