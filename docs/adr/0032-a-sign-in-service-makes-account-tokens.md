# 0032 A sign-in service makes account tokens

Status: Proposed (2026-12-25)

Completes [0031](0031-accounts-belong-to-users-litellm-uses-them.md), which left the sign-in dialog for later.

## Context

A Claude subscription needs `claude setup-token` on the user's own computer and a pasted token. The vendor's command could run for the user, but not in a sandbox, whose agents would see the token, and not with the token passing through the browser.

## Decision

- One small service of the chart, `sign-in`, runs the vendor's own command for a user. It gives the browser, through the gateway, only the vendor's link, and takes the code the user pastes.
- It hands the token to the controller's intake, as the gateway does with a pasted key. Nothing else ever gets it, and nothing is stored in the service.
- It runs no agent and no user's code, only the vendor's command, which is trusted with the service's access to the intake. Only the gateway reaches it; it reaches the intake and the public internet over TLS.
- We don't call the vendors' sign-in servers ourselves, whose protocol is not documented.

A pod per sign-in was the alternative. It would give the controller, which can read every Secret, the right to start pods, and add a sign-in's state to the `Account` object.

## Consequences

- One more pod runs all the time, mostly idle.
- A restart of the service ends the sign-ins under way; they are started again by hand.
- A changed output of the vendor's command breaks new sign-ins, not stored tokens. Pasting a token stays possible.

Details: [account-sign-in.md](../research/account-sign-in.md).
