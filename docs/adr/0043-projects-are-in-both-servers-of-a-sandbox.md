# 0043 Projects are in both servers of a sandbox

Status: Accepted (2026-12-28)

Extends [0041](0041-projects-are-a-job-of-the-platform.md).

## Context

The projects of a sandbox are to be the same in both interfaces (F1), but each server keeps its own list. A project made in Paseo was unknown to the second interface, which then took a sandbox for empty and offered to delete it.

## Decision

- In the image of the second interface a small part of the process that follows the accounts adds each project of one server to the other, with the servers' own commands and with its name.
- Only adding is carried over. What has been in both is kept on the home volume, so a project removed in one interface doesn't come back there and stays in the other. Once it is in neither, it is forgotten, and counts as new when it is made again.
- A server is asked only after its own file has changed. Folders that are gone and those in a server's own home, such as its worktrees, are left out, and so is what the platform's helper is still making.

Carrying removal over as well was the alternative. A mistake, or a server that lost its list, would then empty the other one, with its chats.

## Consequences

- A project removed in one interface has to be removed in the other too.
- A name changed later stays in its interface.
- Sandboxes without the second interface run nothing of this.
