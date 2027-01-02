# 0047 One Paseo server with its own sign-in

Status: Proposed (2027-01-02)

Would supersede [0019](0019-a-user-resource-with-a-home-server.md) for home servers and change [0017](0017-one-front-door-and-one-api.md) and [0023](0023-the-home-server-holds-no-work.md).

## Context

Each user has a Paseo server of their own, and Authelia signs them in before it. Paseo's app from the store can't pass Authelia, and can only do what the Paseo server answers. The owner wants sign-in by OIDC in Paseo itself, one server for all users, our functions in its backend, and the unmodified app working with it. Interfaces should also become swappable ([layers](../research/layers.md)).

Paseo 0.23 has accounts, permissions, sign-in by plugins, and an app that shows a sign-in button when a server refuses it. It doesn't keep users apart: every account sees and reaches every connected host.

## Decision

- **Sign-in** is OIDC with the code flow in the Paseo fork, for any provider. An app is refused with a link to sign in; the end of that sign-in hands it a single-use invite for the account, and it keeps a sign-in of its own. Each connection checks that the user's sign-in still stands.
- **Apart:** in the fork a connected host belongs to an account; nobody else sees or reaches it. On the shared server nobody can run anything, read files or change the server's settings, administrators included. Only the local socket can.
- **Logic stays in the user API.** Paseo's backend passes requests on with the user's own token, never with one that stands for everybody. So T3 and others use the same API.
- A new project asked for in the app gets its own sandbox with the defaults.
- Issuer, client and secret are values of the chart.

## Consequences

- One server instead of one per user, and no relay: the app reaches the public address itself.
- Paseo's code before the sign-in faces the internet, without Authelia in front.
- A hole in the shared server reaches all users' sandboxes. Today it reaches one user's.
- A restart of the server interrupts everybody's view for a moment; the work goes on in the sandboxes.
- It needs Paseo 0.23 in the fork first.

## Open until the trial

Whether work on the shared server can be shut while work in sandboxes goes on; how large the change in the fork is; whether the app takes the invite without copying text. Then an adversarial review, before anything is built.
