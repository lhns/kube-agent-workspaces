# Plan: projects and sandboxes are two things

The plan for the lines P1 to P3 and S1 to S3 of the [spec](spec.md), 25 December 2026. The decision is [ADR 0033](adr/0033-a-sandbox-holds-any-number-of-projects.md).

The checks are done and the [design](research/projects-and-sandboxes.md) follows from them; where the two differ, the design counts.

## What is wrong today
1. "New project" opens the Sandboxes page and its dialog always makes a new sandbox.
2. The Sandboxes page has a "New project" button and no "New sandbox". No sandbox without a project, no second project in one.
3. "Sandboxes" is the second row at the top of the sidebar.
4. Our patch 0003 switched off Paseo's own way to add a project to a running machine (new folder, clone).
5. Code, texts and tests take project name = sandbox name.

## The model
- **Sandbox**: a machine. Has a size, disk, access, costs, on/off. Holds none, one or many projects.
- **Project**: a folder or repository with its workspaces and chats. Lives in a sandbox; a repository may be in several, and Paseo then shows it as one project.
- **Workspace**: Paseo's word, stays: a working copy of a project with its chats.
- **Account**: belongs to the user, works in all sandboxes.
- Projects in one sandbox share its files, access, disk, GitHub sign-in and cost limit. The dialog says so in one line.

## Screens
Sidebar, top: New project. Middle: projects. Bottom, beside Usage: Sandboxes.

**New project** (own dialog, opens over whatever is on screen)
- From: Repository | Empty
- Repository URL and branch, or name
- Sandbox: [one of mine] / [+ New sandbox]
- New sandbox chosen: its name (filled in), "More options" with type, disk, access
- Create

**Sandboxes page**
- Button: New sandbox (name, type, disk, access; no project)
- Card: name, state, its projects (click opens), costs, disk, Start/Stop, More
- "Add project" on a card = the New project dialog with this sandbox chosen
- No "Open" button; the projects are the way in. An empty sandbox says "No projects yet".

## Flows (each is a browser test, desktop and phone)
1. First project: New project, name, Create. Project in the sidebar at once with a spinner, sandbox follows, then the first-task page.
2. Second project in the same sandbox: ready within seconds.
3. Project in a stopped sandbox: the sandbox is started, same spinner.
4. Sandbox without a project: New sandbox, appears on the page, nothing in the sidebar.
5. Private repository: the clone fails, "Sign in to GitHub" in the project's page, then it goes on.
6. Remove one of several projects: the project goes, the sandbox stays. Its files: see "to check".
7. Remove the last project: asks "Delete the sandbox too?", both answers possible.
8. Delete a sandbox with projects: the dialog lists the projects that go with it. Restore brings all back.
9. Same name twice in one sandbox: said in the dialog, before Create.
10. The same repository in two sandboxes: one project in the sidebar; New workspace asks which sandbox; removing the project says what happens in each.
11. Reload or another tab while a project is being set up: the spinner is still there.

## How
- Which dialog: first try Paseo's own Add project sheet with "New sandbox" in its machine list. Our own dialog only if that doesn't fit: Paseo's needs a machine that is already on, and a new project must show at once while its sandbox starts.
- Plugin: New project dialog (if ours) and New sandbox dialog; Sandboxes as a footer item; cards list the projects Paseo knows of that host.
- One Paseo patch: lets our plugin use the create-folder and clone calls Paseo already has. 0003 and 0009 get smaller or change.
- Cloning: into a new sandbox at its start, as today (branch and GitHub sign-in work there and are tested). Into a running one with Paseo's own clone; a branch is offered there only if the checks find a way.
- What is being set up is keyed by sandbox + project, no longer by sandbox name.
- Existing sandboxes and projects stay as they are; nothing to migrate.
- New ADR replaces "one sandbox per project" in 0023 and 0030.

## To check before building (trying only, no product code)
- Clone in a running sandbox: URLs other than GitHub, a branch, a private repository, through our proxy.
- The same repository in two sandboxes: sidebar, New workspace, Remove project.
- What Paseo does with the files of a removed project (we must say it in the dialog).
- Stopped sandboxes: Paseo doesn't list their projects; where the card gets them from.
- Whether the plugin's footer item looks right on the phone.

## Order
A. The checks above, then clickable pictures of the two dialogs, the page and the sidebar. The owner looks at them.
B. Build all flows in one version. No half version is published.
C. All flows are clicked through on the cluster with a throwaway user before it counts as done.

## Which sandbox is proposed
New project proposes the sandbox used last, or a new one if there is none.
