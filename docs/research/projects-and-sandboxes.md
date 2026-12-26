# Design: projects and sandboxes are two things

For the lines P1-P3 and S1-S3 of `docs/spec.md`, the plan `docs/projects-and-sandboxes.md` and ADR 0033. Base: Paseo 0.22.2, main at b3f19ce. "Tried" means tried with real Paseo containers, "read" means read in the code.

Four places differ from the plan, each marked **[differs]**: one way for every project (1), New workspace with a repository in two sandboxes (4.4), Sandboxes on the phone (4.4), and two new patches instead of one (5).

## 0a. The dialog is Paseo's own, extended (25 Dec, asked for by the owner; counts over section 0 and 4.1)

- Base: Paseo's Add project sheet (`add-project-flow/`) with its tabs, GitHub search, keyboard and look. Title `New project`. Only where our plugin runs; elsewhere it is unchanged.
- `Location` becomes `Sandbox`, in the same form: running and stopped sandboxes, then `New sandbox`, the first field under `More options`. The host pill at the top goes. Everything goes to /workspace.
- **Two tabs instead of three (owner, 25 Dec, as in GitHub Desktop): `Empty` and `Git`.** `Empty`: `Name`. `Git`: `Repository` (Paseo's search field and results, placeholder `Search GitHub or paste a Git URL`), `Name (optional)` with the repository's name as placeholder.
- `More options` (owner, 25 Dec): `Sandbox`; in `Git` the branch; for a new sandbox type, disk, access.
- **A new sandbox is the default, always** (owner, 25 Dec): nothing is proposed from the sandbox used last, or from the one Paseo's own controls are at. `Add project` on a sandbox's card chooses that one and opens `More options`, as does a failure after the sheet's new sandbox was created.
- Button `Create project` in both.
- One line above `More options`: `It gets its own sandbox, called NAME.`, or `It goes into the sandbox NAME.` with the note that it is stopped or shared. Type, disk and access are drawn by our plugin.
- Search needs a sandbox that is on and signed in to GitHub. Otherwise the field takes a pasted address, as Paseo has it, and says so in place of gh's error.
- Paseo's `Existing` tab isn't shown where our plugin runs. `Use that folder` (4.3) covers a folder left by a removed project.
- Submit hands over to our server half (`projects.add`) and closes; it doesn't run Paseo's actions. Texts and checks of 4.1 and pages of 4.3 stay.
- **How it is joined (patch 0015, `new-project-in-a-sandbox`, in place of the 0015 of section 5):** a plugin contribution `addNewProject({ id, Component })`, for the bundled plugin only, built like `addModelAccounts` of 0013. The component is mounted once at the root of the app, gets the host props, `openScreen` and `provide(source | null)`, and may draw dialogs of its own (New sandbox from anywhere, the last-project question). While a source is provided, Paseo's sheet is ours:

  ```ts
  interface NewProjectSource {
    sandboxes: { id: string; label: string; stopped: boolean }[]; // id: Paseo's server ID
    newName(project: string): string;                            // what a new sandbox would be called
    NewOptions: ComponentType;                                   // type, disk, access; keeps its own values
    note(id: string): string;                                    // the line below the choice
    check(input: NewProjectInput): string | null;                // the texts of 4.1
    submit(input: NewProjectInput): Promise<string | null>;      // an error to show, or null: the sheet closes
  }
  interface NewProjectInput { sandbox: string | null; name: string; url?: string; branch?: string }
  ```

  `submit` starts or creates the sandbox, calls `projects.add` and goes to the project's page. Without a source the sheet is Paseo's own, unchanged. With one, only `open(sandbox)` chooses a sandbox: `useOpenAddProject` drops the host Paseo passes. The sheet opens from everywhere Paseo opens it, so the part of 0003 that sends `useOpenAddProject` to the Sandboxes page goes without a replacement; the sidebar's `New project` row and `Add project` on a card open it through a function the component gets (`open(sandbox?)`).
- **Buttons are Paseo's own** (R3): patch 0017 lends `Button` to plugins. As in Paseo's settings, a `Delete` that only asks is a ghost button with red text, and the confirming one is filled red.
- **Errors:** a technical failure of a call to our server half shows `Something went wrong here. Try again.`; the detail is in the browser's console.
- **One repository in two sandboxes:** Paseo shows the first name it finds. Accepted; a name typed for the second one may not show.

## 0. Changed after the owner saw the first pictures (counts over everything below)

- **New project has a name field, first in the dialog.** Any text up to 100 characters, spaces and capitals too. It is Paseo's own project name (`project.rename.request`, `customName`), so patch 0014 also gets `rename`. Left empty with a repository: the repository's name, shown as placeholder. Without a repository it is required.
- **No choice between Repository and Empty.** Fields: `Name`, `Repository (optional)` (hint `Its code is copied in. Leave empty to start without one.`), `Branch (optional)` only once a repository is typed, `Sandbox`.
- **No name field for a new sandbox here.** It is derived from the project's name (`derivedName`, then `-2`, `-3`), and the line under the select says `It will be called NAME.` `More options` keeps type, disk and access. The New sandbox dialog on the Sandboxes page keeps its name field.
- **Folder:** a cloned one is named by Paseo after the repository. An empty project's folder is derived from its name the same way as the sandbox's (`project` if nothing is left of it), with `-2` if it is taken. `Pending` therefore has both `name` (shown) and `folder`.
- **Same name twice** in one sandbox is refused by name; the same repository twice in one sandbox by folder.
- The worker renames after the project was added; if only that fails, the project is still done.
- To check while building: which name the sidebar shows for a repository that is in two sandboxes under two names.

## 1. The design in short

1. **Our own dialog** (option B) for New project. Paseo's Add project sheet can't do it: only machines that are on can be chosen, what it is doing lives in the open sheet only, and it has no branch, no new sandbox and no GitHub sign-in.
2. **One way for every project [differs].** The browser creates or starts the sandbox through our API, always without a repository. Then the project is added to the running sandbox with Paseo's own calls: create folder, or clone. The plan cloned into a new sandbox at its start and into a running one with Paseo. That is two ways with two kinds of errors, sign-in and tests. The clone at the start stays in the server for sandboxes that have it and for users of the API; the dialog no longer uses it. What it costs:
   - Paseo stops a clone after 5 minutes; the one at the start has no limit.
   - A host the sandbox may not reach is refused only once the sandbox runs. Today the gateway refuses it at Create.
   - No three tries by itself; there is "Try again".
   - "Kept disks" doesn't show the repository of new sandboxes.
3. **The home server does the adding.** The server half of our plugin waits for the sandbox and calls Paseo there. It goes on when every browser is closed (tried), and two tabs can't do it twice.
4. **One small file** on the home server holds the projects being set up and the last known projects of each sandbox. It answers "reload or another tab" and "stopped sandbox in a new browser".

## 2. Data that is kept

### On the home server: `$PASEO_HOME/kaw-projects.json`

It lies on the home server's volume. Paseo gives a plugin's server no store it can write to (`PluginSettings` has only `read` and `subscribe`; read).

```ts
interface Stored {
  version: 1;
  pending: Pending[];
  known: Record<string /* serverID */, Known[]>;
}
interface Pending {
  id: string;              // crypto.randomUUID()
  serverID: string;
  sandbox: string;         // its name, for texts
  kind: "folder" | "clone" | "existing";
  name: string;            // the folder below /workspace, also what is shown
  url?: string;            // clone
  branch?: string;         // clone
  createdAt: number;       // ms
  listed: boolean;         // the home server has listed the sandbox since
  state: "waiting" | "working" | "failed" | "done";
  failure?: { code: FailureCode; text: string };
  projectId?: string;      // done
  noBranch?: boolean;      // done, but the branch wasn't there
  doneAt?: number;
}
interface Known { id: string; name: string; path: string; kind: "git" | "non_git" }
type FailureCode = "signin" | "private" | "blocked" | "notfound" | "exists" | "timeout" | "other";
```

- Written to `kaw-projects.json.new`, then renamed. A broken or missing file counts as empty. Writes go through one promise chain.
- `known[serverID]` is replaced by every successful look at a sandbox that is online. It is dropped when `hosts.list()` no longer has the server ID. Stopped sandboxes stay listed there, with their name in the metadata (tried). A list that couldn't be read drops nothing.
- A `done` entry goes 10 minutes after `doneAt`. An entry goes when its sandbox was `listed` and no longer is, or when it wasn't listed within 15 minutes.
- **Restore:** a restored sandbox has a new server ID. Its projects, workspaces and chats come back from the disk by themselves, and Paseo rewrites the folder keys to the new ID (tried). `known` fills at the first look. Nothing to migrate.

### In the browser

| Key | Store | What | Change |
| --- | --- | --- | --- |
| `kaw-new-projects` | sessionStorage | `{id, seen}`: projects created in this tab, to open them by themselves | keyed by `Pending.id` instead of the sandbox's name; `createdAt` and `listed` go |
| `kaw-deleting` | sessionStorage | sandboxes being deleted | stays |
| `kaw-hidden-hosts` | localStorage | patch 0012 | stays |

"Used last" is not stored: it is the sandbox of the workspace with the newest `lastPromptAt ?? createdAt` in `useWorkspaces()`, else the only sandbox, else the first by name.

## 3. The plugin's server half

New: `plugin/shared/projects.ts` (types, zod schemas, `defineRpc` contracts), `plugin/server/projects.ts` (logic, takes a `Paseo` interface and a file path so tests need no Paseo), `plugin/server/failure.ts`. `plugin/Dockerfile` copies `shared` and `server` too. `index.server.ts` registers the handlers and keeps the guard hooks.

| RPC | Input | Output |
| --- | --- | --- |
| `projects.state` | `{ fresh?: boolean }` | `{ pending, known }` |
| `projects.add` | `{ serverID, sandbox, kind, name, url?, branch? }` | `{ ok: true, id }` or `{ ok: false, error }` |
| `projects.retry` | `{ id, kind? }` | `{}`; `kind: "existing"` for "Use that folder" |
| `projects.forget` | `{ id }` | `{}` |

- **`state`** looks at each online sandbox (`paseo.hosts.client(id)`, `projects.list()`, `dispose()`) if the last look is over 20 s old, or at once with `fresh`. One look per sandbox at a time, 5 s limit each; a sandbox that doesn't answer keeps its old list. It also starts the worker if something is pending.
- **`add`** checks again what the dialog checks (section 4.1, "Checked before Create") and starts the worker.
- **Every handler keeps `context.paseo`** for the worker. It is one connection of the plugin's own process, made when it starts and not tied to the caller (read), and works after the call returned with no browser connected (tried). After a restart of the home server there is none until a browser asks; then `working` entries count as `waiting` and go on.
- **Worker**, every 2 s while an entry is `waiting`: read `hosts.list()`; when the entry's sandbox is online, set `working` and run, one entry per sandbox at a time:
  1. `projects.list()`. A project with the path `/workspace/<name>` means done. This makes a repeat harmless.
  2. `folder`: `projects.createDirectory({ parentPath: "/workspace", name })`. `clone`: `projects.clone({ repo: url, targetDirectory: "/workspace" })`. `existing`: `projects.add("/workspace/<name>")`.
  3. After an error, list once more: the answer can get lost while the clone finishes.
  4. `clone` with a branch: `projects.switchBranch("/workspace/<name>", branch)`. If that fails: `noBranch: true`, still done.
  5. `done` with the project's ID, and `known` read anew.
  - The connection broke while working (host no longer online): back to `waiting`.

### What went wrong (`failure.ts`)

Paseo's clone returns no error code, only git's text (tried). `failure(text, url)` tests in this order. `HOST` is the URL's host.

| Code | Recognised by | Tried |
| --- | --- | --- |
| `exists` | `already exists` (clone), `errorCode === "directory_exists"` (folder) | yes |
| `signin` | host is github.com and `could not read Username for`, `Authentication failed for` | yes, without a sign-in and with a refused one |
| `private` | the same two on any other host | yes |
| `blocked` | `response 403`, `error: 403`, `Could not resolve host` | the first and last, with a stand-in proxy; the cluster's proxy may answer with the second |
| `notfound` | `not found` | yes |
| `timeout` | `timed out`, `No response to project.github.clone` | the second, after 300 s |
| `other` | the rest; `text` is the last line starting with `fatal:`, without that word, else the whole text | |

GitHub gives the same answer for a private repository and one that doesn't exist, so the sign-in text says "if it's private".

## 4. Dialogs and screens

### 4.0 Where dialogs live

`plugin/client/dialogs-host.tsx` is mounted once at the root of the app (patch 0015) and draws whatever is asked for in `plugin/client/ask.ts`:

```ts
export type Asked =
  | { what: "project"; serverID?: string }   // the sandbox to propose
  | { what: "sandbox" }
  | { what: "last"; serverIDs: string[]; project: string };
export function ask(asked: Asked | null): void;
export function useAsked(): Asked | null;    // useSyncExternalStore
```

It also listens for `kaw-new-project` and `kaw-last-project` (patches 0003 and 0009). The dialogs of a card (stop, access, disk, delete, restore, GitHub) stay on the Sandboxes page.

Not in the sidebar's row: the sidebar isn't always mounted, and Paseo's own controls must open the dialog too.

### 4.1 New project

Opened by: "New project" in the sidebar, Paseo's own "Add project" controls (footer icon, empty sidebar, phone's More menu, command centre), "Add project" on a card, "New project" on the empty Sandboxes page. It opens over whatever is on screen.

| Element | Text |
| --- | --- |
| Title | `New project` |
| Choice (two buttons side by side, the chosen one filled) | `Repository`, `Empty` |
| Repository: field | label `Repository`, placeholder `https://github.com/you/project` |
| Repository: field | label `Branch (optional)`, placeholder `main` |
| Empty: field | label `Name`, placeholder `my-project` |
| Select | label `Sandbox`; options: each sandbox's name, with ` (stopped)` if it is off, then `New sandbox` |
| Under it, a sandbox that is on | `Projects in one sandbox share its files, access, disk, GitHub sign-in and cost limit.` |
| Under it, a stopped one | `It is stopped and will be started.` and the line above |
| `New sandbox`: field | label `Name of the sandbox`, hint `Lower-case letters, numbers and dashes`, filled in |
| `New sandbox`: button | `More options` / `Fewer options`: the access switches, Type, Disk space in GB, as today |
| Buttons | `Cancel`, `Create` |

- Starts with `Repository`. The sandbox proposed: the one passed in, else the one used last, else `New sandbox`. Not offered: sandboxes being deleted or with the state Problem. Without any sandbox the select is left out and the new sandbox's fields show.
- **Name filled in:** from the repository or project name by `derivedName`; `sandbox` if that gives nothing. If a sandbox or a kept disk has it: `-2`, `-3` and so on, cut so that it fits `maxNameLength`. It follows what is typed until the user changes it.
- Cost limit: without costs (`me.cost` missing) the line ends `… disk and GitHub sign-in.`
- What was typed is kept as today when the dialog is closed by a click beside it.

**Checked before Create** (Create is off, the text is under the field once it was left or Create was tried):

| Case | Text |
| --- | --- |
| Address not `https://HOST/PATH`, or with spaces, `?` or `#` | `Use the address you clone from, starting with https://` |
| Name with `/` or `\`, starting with a dot, or over 100 characters | `Use a name without / or \ that doesn't start with a dot.` |
| Branch starts with `-` or has spaces | `This isn't a branch name.` |
| The sandbox has `/workspace/<name>` in `known`, or it is pending there; repository | `SANDBOX already has a project named NAME. Choose another sandbox.` |
| The same; empty | `SANDBOX already has a project named NAME. Choose another name or another sandbox.` |
| Name of the new sandbox taken | `You already have a sandbox named NAME.` |
| Name of a kept disk | `The disk of a deleted sandbox "NAME" is kept. Choose another name, or restore it on the Sandboxes page.` |

The repository's NAME is the last part of its path without `.git`, as Paseo does it, capitals kept. Outer spaces are cut off everywhere.

**Create:**
1. New sandbox: `api.create({name, profile, storage, grants})`, no `repository`. Stopped: `api.patch(name, {powerState: "On"})`. On: nothing.
2. `projects.add`. Remember the ID in `kaw-new-projects`.
3. Close, open the project's page (`project?param.id=…`).

A refusal is shown above the buttons as today, and the dialog stays. If step 1 worked and step 2 didn't, the sandbox now there gets chosen in the select and the text is `The sandbox NAME is there, but the project couldn't be added: REASON`. Create then only repeats step 2.

### 4.2 New sandbox

Opened by `New sandbox` on the Sandboxes page.

- Title `New sandbox`, without an intro line: the Sandboxes page says what one is.
- `Name` (hint as above, placeholder and default `sandbox`, `sandbox-2`…), access switches, `Type`, `Disk space in GB`. All visible, no "More options".
- `Cancel`, `Create`. Afterwards the dialog closes and the card is on the page. Nothing in the sidebar.

### 4.3 The project's page while it is set up

`project?param.id=<Pending.id>`, title: the project's name. Data: `projects.state` every 2 s, and the workspaces from the user API. First match wins.

| State | Text | Controls |
| --- | --- | --- |
| No such entry | `This project is no longer being set up. If it is ready, it is in the sidebar.` | `Go to Sandboxes` |
| Sandbox being deleted | `Its sandbox is being deleted.` | `Go to Sandboxes` |
| Sandbox: Problem | `The sandbox SANDBOX has a problem.` and its message | `Go to Sandboxes` |
| Waiting, sandbox off | `The sandbox SANDBOX is stopped.` | `Start` |
| Waiting, no room for it (4.9) | `The sandbox SANDBOX is waiting for room.`, the limit in words, `It starts by itself once there is room.` No spinner | `Go to Sandboxes` |
| Waiting | spinner, `Starting the sandbox SANDBOX…` (the sandbox's message below, if any), `This can take a few minutes. You can leave this page: the project stays in the sidebar.` | |
| Working, folder | spinner, `Creating the project…` | |
| Working, clone | spinner, `Copying the code…`, `You can leave this page: the project stays in the sidebar.` | |
| `signin` | `The code couldn't be copied. If the repository is private, sign in to GitHub in SANDBOX.` | `Sign in to GitHub`, `Try again` |
| `private` | `HOST asks for a sign-in. Only GitHub can be signed in to from here.` | `Try again` |
| `blocked` | `The sandbox SANDBOX can't reach HOST. Its access decides which addresses it can reach.` | `Try again`, `Go to Sandboxes` |
| `notfound` | `There is no repository at this address, or your account may not see it.` and the address | `Try again` |
| `exists` | `SANDBOX already has a folder named NAME, maybe from a project you removed.` | `Use that folder` |
| `timeout` | `Copying took longer than 5 minutes and was stopped.` | `Try again` |
| `other` | `The project couldn't be created.` and the text | `Try again` |
| Done, `noBranch` | `There is no branch BRANCH. The project is on its default branch.` | `Open project` |
| Done | as today: opens by itself, else `Your project is ready.` | `Open project` |

- Every failed state also has `Remove from list` (`projects.forget`), which goes to the Sandboxes page.
- `Sign in to GitHub`: today's dialog. When the sign-in is complete: `projects.retry`.
- **Opens by itself** as today: if this tab created it and the user is still on our page. Then `projects.ref({hostId, id}).open()`, Paseo's New workspace page with the project chosen. No workspace is opened first, so nothing gets renamed after the sandbox any more. If Paseo in this browser doesn't know the project yet: look again for 5 s, then show `Open project`.
- Any tab on the page opens it when it is done, so a reload loses nothing.

### 4.4 Sidebar

| Place | What |
| --- | --- |
| Top | `New project`, then one row per pending entry: spinner and name; a failed one has the icon `TriangleAlert` instead. A click opens its page |
| Paseo's Hosts menu at the very bottom (patch 0020) | Called `Sandboxes`, with the icon `Boxes`. Lists the sandboxes, not the home server, each with its state (`Running`, `Stopped`, `Starting…`, `Waiting for room`, …). Choosing one opens the Sandboxes page at its card, marked for a moment. At the end `New sandbox` (the dialog of 4.2) and `Manage sandboxes` (the page). On a phone it is the icon in the sidebar's top line; a footer too narrow for its icons has it behind their `More`, as a page of that menu. There is no icon of our own; a stock Paseo, which can't do this, gets one |

- New workspace's host chooser has no `Add host` there: sandboxes are what there is to add. With no sandbox at all, Paseo's ways to start work lead to the Sandboxes page (patch 0003). Paseo's settings keep `Add host`, for machines of the user's own; those are not in the menu.
- `SettingUpItem` asks `projects.state` every 30 s, every 2 s while something is pending. It keeps `known` fresh as long as a browser is open.
- Rows of projects in a stopped sandbox stay in a browser that has seen them; a new browser shows them after the next start (tried). We leave that to Paseo.
- **[differs]** **A repository in two sandboxes** is one row. Its `New workspace` doesn't ask: Paseo chooses one of the two and shows it beside the project's name, where the other can be picked (tried). We keep it so (R1).

### 4.5 Sandboxes page

- Top: `Model costs this month: …`, buttons `Accounts` (until A4), `New sandbox` (primary).
- Line: `A sandbox is an isolated machine. Its projects share its files, access, disk, GitHub sign-in and cost limit.`
- Without a sandbox: `Start your first project`, `Agents work on it in their own safe machine.`, `New project` (primary), `New sandbox`.
- Card, top to bottom:
  1. Name, state.
  2. Its projects, one row each with Paseo's `ProjectIcon`. From Paseo (`useProjects`) while it is on and connected, else from `known`. Pending ones with a spinner.
     - On: a click opens the workspace used last, or New workspace with the project chosen if it has none.
     - Off: grey, no click, and below: `Start the sandbox to open its projects.`
     - None: `No projects yet`
     - Never seen (no `known` entry) and off: `Start the sandbox to see its projects.`
  3. `Model costs: … · Disk: …`
  4. Buttons: `Start` (primary, when off), `Add project`, `Stop` (when on), `More`.
  5. `More`: `GitHub` sign-in (when on), `Access`, `Add disk space`, `Delete`.
- Gone: `Open`, the repository line, the setup notes, the "Accounts:" line.
- **Sandboxes from before with a repository that wasn't cloned** (`repositoryMissing`, and no git project at its folder): `The repository URL isn't in this sandbox yet. If it's private, sign in to GitHub to copy it in.` with `Sign in to GitHub`. The image's sign-in clones it as today; afterwards `projects.add` with `existing`.

### 4.6 Remove a project

One dialog in the app's look (patches 0018 and 0019), never the browser's own box. Where our plugin runs, every `confirmDialog` of the web app is drawn this way; without it, and in the desktop and phone apps, Paseo's is unchanged.

- Title `Remove NAME?`, which stands for the first line of Paseo's text (`Remove "NAME"?`). Then the rest of Paseo's text with its warnings (worktrees, running agents, unsaved work), and `Its chats don't come back if you add it again.` Where the project is in several sandboxes also: `It is in 2 sandboxes: one, two. It is removed from both, and its files stay in both.` (`all of them` from three on.)
- For each sandbox it is the last project of: a checkbox `Delete the sandbox SANDBOX too`, **ticked** (owner, 26 Dec). No checkbox while another project is pending there.
- The text follows the boxes. With one ticked, Paseo's last sentence (that files aren't changed) and `and its files stay in both` are left out, and it ends in `The sandbox and its files go too. You can restore it for 14 days under "Kept disks", then the files are deleted for good.` The names are said where there are several. Where disks are kept for ever: `You can restore it under "Kept disks".`
- `Cancel`, `Remove` (red). While it works the button says `Removing…` and the dialog stays. What fails is shown in it.
- The project is removed first, then the ticked sandboxes, as "Delete" on their card does. If only that fails: `NAME is removed. The sandbox SANDBOX couldn't be deleted: REASON`, with `Close` and `Try again`, which deletes only what is still ticked.
- A host that asks again (changes found while removing) gets the same dialog once more.
- If one of the sandboxes is off, Paseo removes nothing and says that the host isn't connected.

### 4.7 Delete and restore a sandbox

- Delete: `These projects go with it: a, b.` (left out if there are none), then `Its files, chats and sign-ins are kept, and you can restore it under "Kept disks". Until you delete them there, no new sandbox can be named "NAME".` The list is read with `fresh: true`. Its pending entries are forgotten.
- Restore: `The sandbox comes back with its files, projects, chats and sign-ins.` It stays on the page; no project page opens.
- Stop: as today, without `forgetNewProject`.

### 4.8 GitHub sign-in without a project

Today the sign-in opens the project's folder to have a place for its terminal. In a sandbox without that folder this **makes a project** out of whatever is opened (tried: `/home/paseo` appeared in the sidebar). New in `signin/terminal.ts`:

```ts
workspaces.create({ source: { kind: "managed_directory" }, background: true, title: "Sign-in" })
```

It belongs to no project and isn't shown in the sidebar; its terminal works from the browser (tried). Its ID is remembered with the terminal; when the sign-in ends or is cancelled, `workspaces.archive(id, { force: true })`. A left over one is archived at the next sign-in. This needs the client capability the app has; the plugin's server half can't do it (tried). `directory` and `name` go from `SignInDialog` and `startSession`; the composer's sign-in uses the same.

### 4.9 No room (S4)

What a `ResourceQuota` of the namespace refuses is turned into a sentence by the controller: disks (count and size), pods, memory and CPU. It reaches the sandbox's status message, with the `Ready` condition's reason `NoRoom` (the user API's `waitsForRoom`), and the User's for the home server, whose waiting page shows it. The same state is the scheduler's full cluster.

- Our own calls (volume, Service, …) are asked again every 10 s, not with a growing back-off.
- Pods are made by others: the proxy's by its Deployment (condition `ReplicaFailure`), the sandbox's by agent-sandbox (its `Ready` message). Both back off for up to about 17 minutes, so while refused the controller sets an annotation on the Deployment and the Sandbox every 10 s, which has them try at once. No new rights.

## 5. Patches

**[differs]** Two new ones, 0014 and 0015; the plan has one. 0003 gets smaller.

| Patch | Change |
| --- | --- |
| 0003 | `openSandboxes({create})` goes. `useOpenAddProject` sends the window event `kaw-new-project` where our plugin runs, else Paseo's own sheet. The change to `empty-states.tsx` and its test go: Paseo's "Add project" is there again. The rest stays (no work on the home server, `/new` without a sandbox leads to the Sandboxes page) |
| 0009 | New content and name `0009-asks-about-a-sandbox-without-projects.patch`. `sandboxOfLastProject` becomes `emptiedSandboxes(targets) → serverId[]`: for every target, not only a single one. Worked out before the removal, sent after the outcome `removed` as `kaw-last-project` with `{serverIDs, project}`. Adds the text of 4.6 for several sandboxes. `openSandboxes({delete})` goes |
| 0012 | stays: it goes by server ID, not by name or project |
| 0008 | stays |
| 0018 new | `confirm-in-the-app`: `confirmDialog` draws Paseo's sheet and buttons where the bundled plugin runs |
| 0019 new | `remove-a-project-with-its-sandbox`: the dialog of 4.6; the plugin lends `provideSandboxes` |
| 0020 new | `the-hosts-menu-lists-sandboxes`: 4.4 |
| 0014 new | `plugins-can-add-projects`: `PaseoProjectActions` in `packages/client/src/index.ts` gets `createDirectory`, `clone`, `add`, `switchBranch`, each one line onto `createProjectDirectory`, `cloneGithubProject`, `addProject`, `checkoutSwitchBranch` of the daemon client. About 20 lines with types and a test. The first two were tried from the plugin's server half |
| 0015 new | `a-place-for-our-dialogs`: `addRootItem({id, Component})` for the bundled plugin only. The component gets `PluginHostProps` and `openScreen`, which Create needs. Mounted in `_layout.tsx` beside `AddProjectFlowHost`, with the providers and error boundary that patch 0013's `model-accounts/host.tsx` uses. About 70 lines. If the reworked 0013 keeps its host at the root, share the code |

Without 0014 or 0015 (stock Paseo) the plugin must still load: `addRootItem?.()`, and if it is missing, `New project` and `New sandbox` are drawn by the Sandboxes page. Without `projects.createDirectory` `projects.add` answers `This Paseo can't add projects from here.`

## 6. Files to touch

| File | What it assumes now | What it becomes |
| --- | --- | --- |
| `plugin/client/model.ts` | `folder()`: one folder per sandbox; `NewProject`, `forgetNewProject`, `placeOf`, `waitsAt` by sandbox name; `setupText`; form with repository and sandbox in one | `folder()` only for 4.5's old sandboxes; by `Pending.id`; `projectName(url)`, `checkProject()`, `freeName()`, `proposed()`; `newWorkspace` without repository; `pruneProjects`, `setupText` go |
| `plugin/client/open.ts` | opens the folder, names the workspace after the sandbox, `failures` by name | `compose` by host and project ID; `openFolder`, `openNewProject`, `failures` go |
| `plugin/client/driver.ts` | polls the API and opens by sandbox name | polls `projects.state` while this tab waits, opens what is done |
| `plugin/client/project.tsx` | page by sandbox name; `useSandbox`, `missingText`, "Open without it" | page by ID, table 4.3; `useSandbox` only for old sandboxes |
| `plugin/client/sidebar.tsx`, `index.client.tsx` | rows by sandbox name; Sandboxes at the top | 4.4; `addSidebarFooterItem`, `addRootItem` |
| `plugin/client/screen.tsx` | one project per card, `params.new`, `params.delete` | 4.5; both params go |
| `plugin/client/dialogs.tsx` | `CreateDialog` makes both | split into `new-project.tsx` and `new-sandbox.tsx`; Delete, Restore texts; new "last project" dialog |
| `plugin/client/composer.tsx`, `signin/dialog.tsx`, `signin/terminal.ts` | sign-in in the project's folder | 4.8 |
| `plugin/index.server.ts` | "Create a project under Sandboxes." | `Nothing runs on this server. Create a project and choose a sandbox for it.`; RPCs |
| `internal/render/sandbox.go` | `folderScript` makes `/workspace/<sandbox name>` in a sandbox without a repository | **goes**, with `FOLDER`, the workspace mount of `ca-bundle` and their tests. Otherwise an empty project named like its new sandbox, the usual first project, fails with "already exists" |
| `internal/render/sandbox.go` clone, `image/kaw-github-login`, `spec.repository`, `repositoryMissing`, disk annotations, `AllowsRepository` in the gateway | one repository per sandbox, cloned at the start | unchanged; only sandboxes that have a repository use them |
| `internal/render/hostsync.js`, `names.ServerID` | host label = sandbox name | unchanged |
| `test/plugin-ui.sh` | makes `/workspace/notes`; `sed` on `label="New project"` in `screen.tsx` for the upgrade test | folder made by the test's own flow; `sed` on `label="New sandbox"` |
| `test/plugin-ui.py` | `project_page` by name, `new_project`, `remove_project`, `first`, `github`, `restore`, `upgrade`, `kaw-open-*` | section 7 |
| `plugin/test/model.test.ts`, `internal/render/render_test.go`, `patches/paseo` tests (`bundled.test.ts`, `empty-states`) | as above | follow the code |
| `README.md` lines 11-12, `charts/*/README.md`, `docs/user-api.md`, ADR 0022, 0023, 0030 | "one sandbox per project" | glossary: `an isolated machine for your projects`; ADRs: status line "in part replaced by 0033"; user API: a sandbox without a repository starts with an empty `/workspace` |
| `docs/adr/0034-…` new | | The home server's plugin adds projects and keeps `kaw-projects.json` |

## 7. Tests

**Unit** (`node --test`): `failure()` with the texts of section 3; the worker with a fake Paseo (waits, does it once with two callers, goes on after a restart, "exists" and registered is done, lost answer, missing branch, one per sandbox); pruning; `freeName`, `checkProject`, `proposed`; schemas. Go: a sandbox without a repository gets no folder.

**Browser** (`test/plugin-ui.py`), each on 1300×850 and 390×844. In the sandbox containers a `git` in `/usr/local/bin` stands in for the network: `clone` of `https://github.com/someone/online-shop.git` copies a local repository with the branches `main` and `next`; `private-app` prints git's "could not read Username" and exits 128 until `/tmp/signed-github` is there; `slow` waits for `/tmp/go`; all else goes to the real git.

| Flow | Checks |
| --- | --- |
| 1 First project | dialog without a select; Create sends `POST workspaces` without `repository`; row with spinner at once; after the host is listed the first-task page with the project; the project named like the sandbox works |
| 2 Second in the same sandbox | that sandbox is proposed; no `POST`; ready within 10 s; both in the sidebar and on the card. Once empty, once a repository with the branch `next` |
| 3 Stopped sandbox | `(stopped)` in the select; `PATCH powerState On`; spinner; opens |
| 4 Sandbox without a project | card says `No projects yet`; no row in the sidebar; GitHub sign-in there adds no row |
| 5 Private repository | `Sign in to GitHub`; after signing in it goes on by itself; `Try again` without it fails again |
| 6 Remove one of several | gone from sidebar and card; no checkbox; folder still there; adding the same again offers `Use that folder` |
| 7 Remove the last one | a ticked checkbox; unticked: sandbox with `No projects yet`; ticked: `DELETE` sent, and a refused one is shown in the dialog |
| 7a Sandboxes menu | states, `Stopped` too; a choice leads to the card; `New sandbox`; no `Add host` |
| 7b No room | the project's page and the card say which limit, without a spinner; it goes on by itself |
| 8 Delete with projects, restore | dialog names both; after Restore, with a new server ID on the same volume, both projects and a chat are back |
| 9 Same name twice | text under the field, Create off; also for a pending one and in a stopped sandbox in a fresh browser |
| 10 One repository in two sandboxes | one row; New workspace shows one sandbox and its chooser lists both; confirmation names both; a checkbox for each one left empty |
| 11 Reload, other tab, other browser | `slow` running: row and page there after a reload, in a second tab and in a fresh browser context; closing all pages and coming back finds it done |

Also: Paseo's own "Add project" controls open our dialog; the `sed` upgrade test; the plugin disabled gives Paseo's own sheet.

**On the cluster** (R5), all flows with a throwaway user, and these three the lab can't show: which text a host gives that the proxy refuses; a repository that a signed-in account may not see; a large repository through the proxy (300 MB took under a minute without it; Paseo stops at 5 minutes).

## 8. Order of work

1. Patches 0014 and 0015, and `internal/render`.
2. Server half with unit tests.
3. Sign-in terminal (4.8), as the old screens can use it at once.
4. Dialogs, project page, sidebar, Sandboxes page.
5. Patches 0003 and 0009, browser tests, docs and ADR 0034.

One release, as the plan says.

## 9. Settled

1. Paseo's confirmation for removing a project gets the sentence `Its chats don't come back if you add it again.` The owner sees before and after.
2. On the phone "Sandboxes" stays in Paseo's "..." menu. Since 26 December it is the Hosts menu itself (4.4).
3. One way of copying code, with its costs.
4. New workspace stays Paseo's own for a repository in two sandboxes.
