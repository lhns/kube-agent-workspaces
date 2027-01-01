# 0046 My setup is files for the home, and a script

Status: Proposed (2027-01-01)

Uses the way of [0038](0038-running-sandboxes-follow-the-accounts.md) and the helper of [0041](0041-projects-are-a-job-of-the-platform.md). There is no 0045: that draft had a field and a way in per tool, and was not merged.

## Context

Users want their own instructions, skills, settings and programs in all their sandboxes. Tools come and go, so the platform must not know them. The user's files in a sandbox must not be lost, and switching the setup off must take it out.

## Decision

- A setup is a list of files, programs and links for the home folder, and one script. It is an object of its own, `Setup`; only the user API writes it.
- The controller shows it to each sandbox that uses it as a ConfigMap in a projected volume, and changes an annotation of the pod so that it arrives at once. Switched off, the list is empty.
- The sandbox's helper keeps a record of what it put where. It replaces or removes a path only if it is still exactly that. Everything else stays, and the page says so.
- The script runs in the background, once per version of the setup.
- The platform's own folders (`.paseo`, `.t3`, `.kaw`) can't be part of a setup. Nothing else is checked. What the platform needs is instead set where the user's files don't outrank it: Codex's notes, Claude Code's account, git's sign-in.

Alternatives:

- *Links into a read-only folder, as Home Manager and stow make them.* git, Codex, omp, mise and npm then fail when they write their settings.
- *Merging the sandbox's changes with the user's.* It can write files that no program reads.
- *chezmoi or Home Manager as the mechanism.* One doesn't remove files, the other brings 2 GB. Both can be used from the script.
- *An image per user.* Needs a build service, and a restart for each change; the disk hides the image's home.

## Consequences

- A new tool needs no change of the platform. One text reaches all agents through links the user can see and change.
- A wrong file can break an agent or git in all sandboxes that use the setup, until it is corrected or the switch is off. The sandbox stays reachable.
- What the script installed stays.
- A file that a program changes by itself, such as Codex's settings, no longer follows the setup in that sandbox until the user says so.
- Each sandbox that uses it holds a copy of up to 900 KB in etcd, and a helper of about 50 MB in memory.

Details and measurements: [my-files.md](../research/my-files.md).
