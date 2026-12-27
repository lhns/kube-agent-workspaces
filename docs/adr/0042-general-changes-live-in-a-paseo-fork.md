# 0042 General changes to Paseo live in a fork

Status: Accepted

## Context

Our patches mix what makes Paseo better anywhere with what only sandboxes need. The owner wants the first without the platform. Upstream closes pull requests by default, so sending them there is no plan.

## Decision

- [lhns/paseo](https://github.com/lhns/paseo), branch `fork`: a Paseo release plus one commit per general change, listed in its `FORK.md`. No plugin, no API of ours, no name of ours in its code.
- It is the one home of general changes. The platform will be built on it and keep in `patches/paseo` only what needs sandboxes or gives our plugin a way in.
- The switch comes once the fork's first version is done; until then the platform's patches stay as they are.

## Consequences

- A wish for Paseo is first sorted: general goes to the fork, the rest here.
- Patches that act "only where our plugin runs" have to be rewritten for the fork, not copied.
- Until the switch some changes exist twice.
- A new Paseo release is taken in the fork first, then here.
