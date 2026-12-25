# 0033 A sandbox holds any number of projects

Status: Accepted (2026-12-25)

## Context

[0023](0023-the-home-server-holds-no-work.md) and [0030](0030-a-project-comes-and-goes-with-its-sandbox.md) made one sandbox per project. The first user wants to create both independently. Paseo can hold many projects on one machine; only our interface couldn't.

## Decision

- A sandbox is a machine and holds none, one or many projects. Each can be created without the other.
- "New project" asks which sandbox, one there is or a new one, and proposes the one used last.
- Removing the last project of a sandbox asks whether the sandbox goes too.

This replaces "one sandbox per project" in 0023, and in 0030 that removing the last project deletes the sandbox. The rest of both stays.

## Consequences

- Projects in one sandbox share its files, access, disk, GitHub sign-in and cost limit. Whoever wants them apart takes a new sandbox; the dialog says so.
- Costs are counted per sandbox, not per project.
- A sandbox's name says nothing about its projects any more.
