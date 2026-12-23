# 0013 Users come from Authelia and own sandboxes

Status: Proposed (2026-12-22)

## Context

Several people will use this. Authelia already provides sign-in with groups from LLDAP. Its login header, its OIDC name claim and the Kubernetes API all give the same user name.

## Decision

That user name identifies a user. A user owns any number of sandboxes, and each sandbox has exactly one owner. A `User` object holds what each user needs ([0019](0019-a-user-resource-with-a-home-server.md)). The user's own token stops at the gateway.

## Consequences

- The gateway must remove the Authelia cookie and the `Authorization` header. Authelia's cookie is valid for the whole domain, so a sandbox could otherwise act as the user everywhere.
- A user who leaves the required group is refused at the gateway; stopping the sandboxes comes later; the volumes stay.
- Renaming a user in LLDAP breaks the link to their sandboxes.
- A cluster admin can read everything in a sandbox, including the owner's subscription logins.
