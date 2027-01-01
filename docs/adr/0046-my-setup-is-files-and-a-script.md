# 0046 My setup is files for the home, and a script

Status: Proposed (2027-01-01)

Uses the way of [0038](0038-running-sandboxes-follow-the-accounts.md) and the helper of [0041](0041-projects-are-a-job-of-the-platform.md). There is no 0045.

## Context

Users want their own instructions, skills, settings and programs in all their sandboxes. Tools come and go, so the platform must not know them. The user's files in a sandbox must not be lost, and switching the setup off must take it out.

## Decision

- A setup is files, programs and links for the home folder, and one script. It is an object of its own, `Setup`; only the user API writes it, each entry by itself.
- The controller shows it to each sandbox as a ConfigMap in a projected volume, and changes an annotation of the pod so that it arrives at once. Switched off, it is empty. It never keeps a sandbox from starting or stopping.
- The sandbox's helper notes a hash of what it put where, during a change of both states. It replaces or removes a path only if it is still one of them. Everything else stays, and the page says so.
- The script runs in the background when its text isn't the one last begun in this sandbox, and when the user asks. That, and replacing a file the sandbox changed, are requests to the helper, stored nowhere.
- The platform's own folders (`.paseo`, `.t3`, `.kaw`) can't be part of a setup. Nothing else is checked. What the platform needs is set where the user's files don't outrank it: Codex's notes, Claude Code's account, git's sign-in.

Alternatives:

- *Links into a read-only folder, as Home Manager and stow make them.* git, Codex, omp, mise and npm then fail when they write their settings.
- *Merging the sandbox's changes with the user's.* It conflicts in most cases, and can write a file that no program reads.
- *One ConfigMap per user.* No copies, but a sandbox with the switch off would show the setup.
- *An image per user.* Needs a build service, and a restart for each change; the disk hides the image's home.

## Consequences

- A new tool needs no change of the platform. One text reaches all agents through links the user can see and change.
- What a program keeps in a file it writes itself needs a line in the script.
- A wrong file can break an agent or git in all sandboxes that use the setup, until it is corrected or switched off in the interface.
- What the script installed stays.
- A name typed in `~/.gitconfig` is on all commits, also where a Git account is chosen.
- Each sandbox that uses it holds a copy of up to 900 KB in etcd, and a helper of about 50 MB in memory.

Details and measurements: [my-files.md](../research/my-files.md).
