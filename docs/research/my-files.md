# My setup: files for the home, and a script

Design for a user's own setup in their sandboxes (U1 to U6 of [spec.md](../spec.md)). Nothing here is built. Decision: [ADR 0046](../adr/0046-my-setup-is-files-and-a-script.md).

Tried on 1 Jan 2027 with `workspace-second-ui:044aa41` (Claude Code 2.1.354, Codex 0.179.0, OpenCode 2.6.6, omp 19.8.8, mise 2026.12.10) in a container without rights, with the stand-in of `test/harness-requests` recording what agents send, and in pods under gVisor and Kata. The helper was a throwaway prototype.

## 1. In short

- A setup is **files for the home folder**, and **one script**. Neither the platform nor the page knows what a file is for.
- A helper in the sandbox puts ordinary files in place. **It only replaces or removes a file that is still exactly what it put there.** Everything else is the sandbox's and stays.
- Switched off means: there are no files and no script. So adding, changing, removing and switching off are one mechanism.
- The script runs in the background and installs programs, with mise or anything else. It also sets what a program keeps in a file it writes itself.

## 2. Constraints

| | |
|---|---|
| O1 | One mechanism: a new tool, skill, setting or shortcut needs no code from us |
| O2 | Typed or edited in the settings of both interfaces, one place for it. Nothing from the user's computer, no fixed repository |
| O3 | "Use my setup" per sandbox: on for new ones, off for old ones. Off takes it out again |
| O4 | What the sandbox or project has itself wins. Its files are never overwritten or lost |
| O5 | Counts without a restart where possible; the user is told where not |
| O6 | Programs too |
| O7 | One text of instructions reaches all four agents |
| O8 | Plain words, no raw errors, usable on a phone |
| R1 | Agents read everything in a sandbox, and none may change the stored setup |
| R2 | No root; an allow list and a proxy; gVisor or Kata; home and workspace on one disk that outlives pods |
| R3 | The platform's own things keep working, and there is a way out from the interface |
| R4 | 256 KiB for all annotations of a pod, 1 MiB for a ConfigMap, about 1.5 MB for an object |
| R5 | Some programs rewrite their files in the home themselves |

## 3. Findings

### Ordinary files, not links into a read-only folder

With a link into a folder of root's, `git config --global`, `codex mcp add`, `codex features enable`, `omp config set`, `mise settings set`, `npm config set` and `claude plugin install` fail, most with `Permission denied`. `sed -i` turns the link into a file. With an ordinary file all of them work. Links between two places of the home work in git and in all four agents.

### Agents

One text at `~/.claude/CLAUDE.md` with links at `~/.codex/AGENTS.md` and `~/.omp/agent/AGENTS.md`; OpenCode reads Claude's file by itself. Skills in `~/.claude/skills`, with a link at `~/.agents/skills` for Codex. Text and skill reached all four agents in Paseo and T3, and a changed one the next new chat. Codex in T3 needs the first repair below.

### What a command of an agent sees

| Added while the sandbox runs | Claude Code | Codex | OpenCode | omp |
|---|---|---|---|---|
| a program in `~/.local/bin` or installed by mise | yes | yes | yes | yes |
| a variable in `~/.bashrc` | yes | yes | **no** | **no** |

### Files that programs write themselves

- **Codex** adds `[projects."/workspace"] trust_level = "trusted"` to `~/.codex/config.toml` at the first chat in a repository. It doesn't when the trust is already in its system-wide file, and a running Codex reads that file again for each new chat: with a repository listed there only after the start, chats in it, in a folder below it and in its worktree wrote nothing. Trust of `/workspace` alone isn't enough for the repositories in it, whether passed at the start or listed, and T3 has one Codex for all its chats, so passing a folder's trust at the start doesn't reach projects made later. After chats in Paseo and T3 with the trust listed, the user's file wasn't touched.
- **Claude Code** keeps its MCP servers for a user in `~/.claude/.claude.json`, which it writes at every start (188 KB after one). The same under `mcpServers` in `settings.json` is ignored. `claude mcp add` a second time fails; `claude mcp remove` before it makes a line that can be repeated.
- **Merging both versions** with `git merge-file` conflicted in three of four cases with Codex's addition, also in the plain one of switching off. Once it reported no conflict and wrote a TOML file that no program can read.

### Delivery

Seconds from the answer of the cluster until a program in the pod read the new content, under gVisor and Kata:

| | |
|---|---|
| ConfigMap in a projected volume, and an annotation of the pod changed right after, up to 900 KB | 0.1 to 0.4 |
| without the annotation (gVisor) | 25 and 38 |
| a ConfigMap that is only made after the pod started, in an optional volume | arrives the same way, and so do its changes |

That an annotation makes the kubelet look at once is [documented](https://kubernetes.io/docs/tasks/configure-pod-container/configure-pod-configmap/). In a `configMap` volume, which isn't projected, the file is gone under Kata after the first change.

### Starting

The files of a setup (72, 560 KB) laid out before the servers start. Seconds from the start script until Paseo answers, in turns; T3 waits for Paseo as it does today:

| | Without | With |
|---|---|---|
| gVisor | 11.7, 11.8, 12.2, 12.0 | 11.6, 10.7 |
| Kata, one CPU, without the very first start (16.3) | 9.5, 9.4, 9.2 | 9.9, 10.2 |
| Kata, and the script keeps the CPU busy from the start, `nice -n 19` | 11.9, 9.1 | 10.6, 10.1 |

So about half a second under Kata, and nothing to be seen under gVisor. The laying out itself took 0.2 and 0.3 s.

### The record

The prototype went through every line of the tables in section 4 and came out as they say. It was killed at each of its 45 steps in five changes, and was right after the next start each time. In 1,400 random rounds of setups, changes in the sandbox and 499 crashes, no file of the sandbox was changed, and every other one was as in the setup. With a full disk nothing was half done, files could still be taken out, and with room again everything arrived.

### Too much memory

A script that takes all memory: under Kata only the script was killed, and the sandbox went on. Under gVisor the whole sandbox was killed and started again, and Kubernetes says `OOMKilled`; the note then still said that the script runs. That it was for lack of memory only the pod's last state says, which the controller reads already (`status.go`).

### What a setup can break

Broken files of all kinds, `exit 1` in every shell file, and programs in `~/.local/bin` with the names of `node`, `sh`, `env`, `git` and others: Paseo starts, T3 doesn't, because of `setsid` alone, which `second-ui/box/run` takes from the user's PATH. In the platform's own folders:

- A broken `~/.paseo/config.json` ends the container at every start.
- A broken file in `~/.t3` keeps the accounts there from following.

**Correct files can do more harm than broken ones.** Tried in both interfaces:

| In the user's file | Today | Repaired |
|---|---|---|
| `developer_instructions` in `~/.codex/config.toml` | the platform's notes are gone in Codex | both are there: the notes as `additional_developer_instructions` in `/etc/codex/requirements.toml` |
| `env.ANTHROPIC_BASE_URL` in `~/.claude/settings.json` | no account works in Claude Code | they work: the account's variables also as `--settings FILE`, which outranks the user's file |
| `[credential] helper =` in `~/.gitconfig`, which `gh auth setup-git` writes for GitHub | the Git accounts are off | they work: our helpers as `GIT_CONFIG_COUNT` and so on, which come after the file. Commands of all four agents have these variables |

An agent in the sandbox can write such files today.

### T3's second Codex home

`second-ui/box/setup.js` gives each account a `shadowHomePath`, a folder of links to `~/.codex`. Codex writes files of its own into it, and T3 refuses to start Codex when an entry that should be a link is a file. In a container a chat in T3, one in Paseo and a restart were enough. Without it the same steps work, and **a chat still changes between two Codex accounts**: the next request had the other account's key and all of the earlier text, as it does with the second home. What the second home carries is a sign-in folder for each account. Ours have their key in a variable and don't use it; accounts with a ChatGPT sign-in in the sandbox would need another way.

### How others do it

[GitHub Codespaces](https://docs.github.com/en/codespaces/setting-your-user-preferences/personalizing-github-codespaces-for-your-account), [Coder](https://coder.com/docs/user-guides/workspace-dotfiles.md), [Ona](https://ona.com/docs/ona/configuration/dotfiles/overview) (Gitpod) and [DevPod](https://devpod.sh/docs/developing-in-workspaces/dotfiles-in-a-workspace) take a repository of files for the home and run one script from it. That is the same shape. We take over that existing files aren't overwritten (Gitpod) and that a script can't ask (Ona). None of their pages describes taking a setup out again.

chezmoi leaves a file whose source is gone, stow and Home Manager make links. All can be used from the script; none can be the mechanism.

## 4. Design

### The invariant

> The helper writes or removes a path only if what is there is what it last put there, or if nothing is there and it has no note of ever having put something there.

| What is at the path now | |
|---|---|
| what the helper put there | it becomes what the setup says |
| something else, and the setup says nothing new | nothing happens |
| something else, and the setup says something new | it stays, and the page says so |

The cases follow from it: a file the sandbox had already, one that a program changed, and one that was deleted there all stay as they are. One taken out of the setup goes, as all do with the switch off. The note is on the disk, so a restored disk goes on where it was. Projects share one home and one helper.

**The note** is one small JSON file, `~/.kaw/setup/record.json`, renamed into place. For each path it has a hash of what was put there (content, link or program). Before a change it has both, `{was, next}`, and the path is the helper's if it is either; once the change is made, `was` goes. So a crash or a full disk leaves no path unknown. Taking away comes before putting in place, so that a link can become a folder and back. A folder without any file in it counts as nothing.

### The script

- It runs with bash as the sandbox's user, in the home, with the variables and the PATH that agents have, at the lowest priority. Nothing can be typed into it.
- **It runs when its text isn't the one last begun in this sandbox.** That covers a changed script and the switch turned on, since a setup that is off has no script. And it runs on "Run again". Saving a file never starts or stops it; the page then offers "Run the script again".
- The sandbox is usable meanwhile.
- No time limit, as no constraint names one. The page says since when it runs. A changed script, "Run again" and the switch stop it. What it started apart from itself may go on.
- It has ended when bash ends, even if something it started still runs.
- If the sandbox restarted while it ran, it isn't begun again by itself, as it may be the reason.
- The last 16 KB of its output are kept and shown as plain text.

### What isn't one more file

A setting that a program keeps in a file it writes itself goes into the script, as a line that can be repeated. The page's example:

```sh
claude mcp remove -s user docs
claude mcp add -s user docs -- docs-server
```

An MCP server elsewhere also needs its host allowed for the sandbox, and its login would be readable by agents.

### Stored

```yaml
kind: Setup                # new; one per User, with its name
spec:
  files:                   # by path, so that none is there twice
    .claude/CLAUDE.md: {content: "…", changedAt: …}
    .codex/AGENTS.md: {link: .claude/CLAUDE.md, changedAt: …}
    .local/bin/today: {content: "…", executable: true, changedAt: …}
  script: {content: "mise install\n", changedAt: …}
---
kind: Workspace
spec:
  useSetup: true           # absent: off
```

An object of its own, because `User` is written anew with every change of the costs, and because the gateway then needs no right to change a `User`, which also holds the budget.

A link leads to another place of the home, file or folder.

**Size: 900 KB in all**, as written for the sandbox. Gateway and controller use the same function for it.

### Refused when saving

| | Sentence |
|---|---|
| `.paseo`, `.t3`, `.kaw` and below, also as the end of a link | `~/.paseo belongs to the platform, so it can't be part of your setup.` |
| not below the home | `Files can only be in the home folder. Start the path with ~/.` |
| a path below a file or link of the setup | `~/.agents/skills is a link here, so nothing can be put below it.` |
| not text | `This file isn't text. Let the script download it instead.` |
| too large | `Your setup is too large: 1.1 MB, and 900 KB fit. Let the script download what is large.` |

The first line is the only list. It names our folders, and grows when we add a server, not when a user finds a new program.

### API

Only for the signed-in user, never reachable from a sandbox, as the accounts.

| | |
|---|---|
| `GET setup` | files and script with a `version` and `changedAt` each, the size, and `example`, the start for instructions: one file of the gateway, the same for both interfaces |
| `PUT setup/file` | `{"path", "from"?, "version"?, "content" or "link", "executable"?}`. `from`: it was there before |
| `DELETE setup/file?path=…&version=…` | |
| `PUT setup/script` | `{"content", "version"?}` |
| `GET workspaces/{name}/setup` | asks the sandbox, as for projects, and stores nothing |
| `POST workspaces/{name}/setup/run` | `{"version"}` of the whole setup |
| `POST workspaces/{name}/setup/replace` | `{"path", "seen"}` |

- **Each entry is saved by itself.** Two windows that change different files don't touch each other. For the same one, 409: `This file was changed in another window. Copy your text, then reload the page.`
- These `PUT`s may have 2 MB instead of 16 KB.
- `POST workspaces` takes `"useSetup"`. Left out it is on; for a restored disk it is what it last was there, which the controller keeps on the volume as it does the repository, and off for a disk from before. `PATCH workspaces/{name}` takes it too.
- The gateway writes with the cluster's strict check of fields, so that an old CRD refuses instead of dropping them: `Your setup can't be saved yet: the administrator has to update the platform's CRDs.`

`run` and `replace` are requests to the helper, once, and stored nowhere. `run` names the version it is for: a file saved a moment ago must be there first, so the gateway tries for up to 10 seconds. `replace` names the content the user was told about; if it has changed since, nothing happens and the page asks again. The gateway passes on only a path of the setup, or one the helper says it kept; the helper acts only on the latter. The old file goes to `~/.kaw/setup/replaced`.

The helper's answer:

```json
{"version": "…", "full": false,
 "kept": [{"path": ".claude/settings.json", "why": "changed", "seen": "3f9a…"}],
 "script": {"state": "failed", "since": "…", "seconds": 4, "output": "…"}}
```

`why` is `there`, `changed`, `deleted` or `blocked`: a folder is where the file should be, or a file where a folder is needed. The script's state is `running`, `done`, `failed`, `killed` or `interrupted`. Unknown words and paths with control characters are dropped. Whether `interrupted` was for lack of memory the gateway takes from the sandbox's status, where the controller puts the pod's last state.

### Into the sandbox

1. The controller writes the ConfigMap `<sandbox>-setup` with one key, `setup.json`: files, script and version. With the switch off there are none. It writes only when the version changed, and watches ConfigMaps by their metadata, so it doesn't hold the contents.
2. Then it puts the version into an annotation of the pod, as [0038](../adr/0038-running-sandboxes-follow-the-accounts.md) does. If the kubelet is late, the file still comes within about a minute.
3. The pod shows it in `/etc/kaw/setup`, read-only, in a projected volume that may be missing. **A setup never keeps a sandbox from starting or stopping**: if it can't be written, the last one stays and the sandbox has a warning.
4. At the start, `entrypoint.sh` lays the files out once, after the platform's own and before the servers, for at most 10 seconds. What isn't done by then the helper does later.
5. The helper starts when the proxy's variables are set, so that the script has them. It is `projects.js`, which answers on port 3775 already; with the setup on it stays, at 46 MB, looks at the file every second and begins the script.

### Both interfaces

Page **My setup** in the settings, after Accounts:

- `Your own files, in the home folder of every sandbox where “Use my setup” is on, and a script that installs your programs. New chats and commands use a change within seconds. An open chat keeps what it started with.`
- `Agents can read all of it. Don't put passwords or tokens here.`
- The list of files, each with its size and when it was last changed, "Add file", "Add link", and the script.
- With nothing there: `Nothing here yet. Your sandboxes stay as they are.` and `Start with instructions for all agents`. That adds one text and three links, which are the user's from then on. So O7 is met **without the platform knowing an agent**: a fifth is one more link.
- A file's page: where, content, "Can be run as a program". After saving: `Saved, and in blog and notes`, and with a script: `Does your script use this file? It only runs again when you say so.` and "Run the script again", for the sandboxes that run.
- At `~/.gitconfig`: `A name and address here are used for commits in all your sandboxes, also where a Git account is chosen. A project can set its own.`
- The script's page: `Runs in the background in each sandbox: when you change it here, when you turn the setup on there, and when you press Run again. So write it so that it can run twice. It can't ask anything. What it installs stays when you turn the setup off.` Below it the last run in each sandbox, with "Run again".

Switch **Use my setup** on every sandbox's card and under "More options" of New project, in New sandbox and in Restore. Below it only what needs attention:

| | Sentence | Button |
|---|---|---|
| `changed` | `~/.claude/settings.json was changed in blog, so it stays as it is there.` | Use mine |
| `there` | `blog already had its own ~/.npmrc, so yours isn't used there.` | Use mine |
| `deleted` | `~/.local/bin/today was deleted in blog, so it stays away.` | Use mine |
| `blocked` | `~/.foo/a can't be put into blog, because something else is there.` | |
| kept, switch off | `~/.claude/settings.json was changed in blog, so it is still there.` | Remove |
| script `failed` | `Your setup script failed in notes.` | Show |
| `killed`, or `interrupted` by too much memory | `Your setup script needed more memory than notes has.` | Show |
| `interrupted` otherwise | `notes restarted while your setup script ran.` | Run again |
| script `running` | `Your setup script has been running in notes for 4 minutes.` | Show |
| `full` | `The disk of notes is full, so not all of your files are there.` | Add disk space |
| a pod from before | `notes gets your setup after a restart.` | Restart |
| an old image | `The image of notes is too old for this. Ask your administrator to update it.` | |
| no answer | `notes doesn't answer right now, so nothing was changed. Try again in a moment.` | |
| stopped | `notes is stopped. It gets your setup when it starts.` | |
| just switched off, with a script | `Your files were taken out. What your script installed is still there.` | |

More than two kept files are one line, `5 files stay as they are in blog.`, with "Show".

### Not supported

| | What the user reads |
|---|---|
| Taking out what the script installed | `What it installs stays when you turn the setup off.` |
| Variables for all agents | in the help: `Variables in ~/.bashrc reach terminals, Claude and Codex, but not every agent. A program in ~/.local/bin reaches all.` |
| Secrets, open chats, files that aren't text | the sentences above |
| Following a repository | the script can clone one the sandbox reaches, and fetch it with "Run again" |

## 5. When something goes wrong

| | |
|---|---|
| A file breaks a program | Correct it on the page. Or switch the setup off |
| A program changed the broken file | "Use mine", or "Remove" when switched off |
| The script or an agent breaks `~/.paseo/config.json` | Switching off doesn't repair that. The start puts an unreadable one aside and begins with a new one (step 0) |
| The script hangs or takes too much | It has the lowest priority. Switch off, or change it |
| The disk is full | Files can still be taken out. The rest arrives once there is room |
| The `.gitconfig` is broken | git says so in every command until it is corrected. The platform's own clone of a new project doesn't read it, as the first clone of a sandbox doesn't today |

**Where the constraints don't fit together:**

- **O3 and O6.** What a script did can't be undone. Only files come out again.
- **O3 and O4.** A file of the setup that the sandbox changed is both. It stays, and is named.
- **O1 and R3.** Whatever can set up every tool can also break one. What is promised is that a setup can be corrected and switched off from the interface. The platform's notes, accounts and servers withstood what was tried, with the repairs of step 0.

## 6. Safety

- **Agents can read all of it**, and the script's output. The page says so.
- **No agent can change it.** The stored setup is behind the user API, the file in the sandbox belongs to the kubelet. An agent can change its own home, and ask its own sandbox's helper to run the script or replace a file, which it could do itself. What the helper says is shown as text, and only known words choose a sentence.
- **Nothing new can run.** Files and script have the rights an agent has: same user, same proxy, no root.
- **A setup reaches all sandboxes of its user.** Whoever can use the user's browser session can already start agents in them.
- The gateway gets `get`, `create` and `patch` for `setups`, nothing else new.

## 7. Work

| Step | Files | Tests |
|---|---|---|
| 0. Repairs that are right without a setup too | see below | |
| 1. Kind, field, size | `api/v1alpha1/setup_types.go`, `workspace_types.go`, new `internal/setup`, CRDs in chart and `config`, roles | envtest: 900 KB fit; the gateway can write `setups` and still no `users` |
| 2. Controller | `internal/render/setup.go`, `sandbox.go`, `internal/controller/reconciler.go`, `disk.go` | a change reaches only the owner's sandboxes, and the pod stays; off gives none; a setup that can't be written keeps nothing from starting or stopping; nothing is written without a new version; the switch comes back with a disk; a restart for lack of memory is in the status |
| 3. Gateway | `internal/gateway/setup.go`, `api.go`, `docs/user-api.md` | every refusal; two windows, same and different files; another user's setup; an old CRD; a sandbox that doesn't answer or says unknown things |
| 4. Helper | `image/setup.js`, called by `projects.js`; `projects.sh`, `entrypoint.sh` | `image/setup-test.sh`: the tables of section 4; killed at every step; random rounds; a full disk; the script failing, hanging, asking, leaving something running, writing 50 MB. Start time as in section 3 |
| 5. Agents | `test/harness-requests/my-setup.sh` | the example reaches all four agents in both interfaces, and a change the next chat. Runs before a new version of an agent is published |
| 6. Paseo | `plugin/client/setup.tsx`, `sandboxes.tsx`, `dialogs.tsx`, `new-project.tsx` | `test/plugin-ui.py`, computer and phone |
| 7. T3 | `second-ui/web/package/Setup.tsx`, its route, `Sandboxes.tsx`, `SandboxDialogs.tsx`, `newProject.tsx` | `test/second-ui-pages.py` |

Step 0, each alone:

| | Files | Test |
|---|---|---|
| No second Codex home in T3 | `second-ui/box/setup.js` | `second-ui/box/test.sh`: T3, Paseo, restart, T3; a chat changes between two accounts |
| Codex's trust in its system-wide file, which becomes a link to one the helper writes: the image's settings, and every folder in `/workspace`. `projects.js` adds a new project's before the servers know it | `image/Dockerfile`, `projects.js`, `entrypoint.sh` | `~/.codex/config.toml` stays as it was after chats in both, also in a worktree. The link's target is there before anything runs Codex: without it Codex has no `sandbox_mode` and would only read, and with a broken one it doesn't start. Then it is written anew |
| The notes for Codex in `requirements.toml` | `image/Dockerfile` | the notes arrive with a `developer_instructions` of the user's |
| Claude Code's account also as `--settings` | `image/litellm-setup.js`, `second-ui/box/setup.js` | the account works with another address in `settings.json` |
| git's helpers as variables | `image/entrypoint.sh` | `image/test.sh`: with an emptied list of helpers |
| `/usr/bin/setsid` | `second-ui/box/run` | another `setsid` in `~/.local/bin` |
| An unreadable settings file of our servers is put aside | `image/entrypoint.sh`, `paseo-setup.js`, `second-ui/box/setup.js` | start with broken files |

Step 0 can go at once; the notes go before or with Codex's trust, as its system-wide file can then be written by agents. 1 comes before 2 and 3; 4 needs only the form of `setup.json`; 6 and 7 need the API, and 7 can come later than 6. Running sandboxes get the volume at their next restart.

## 8. To check on the cluster

- [ ] The whole way, from "Save" to a new chat, with the real controller and agent-sandbox, under gVisor and Kata: below 10 s with 900 KB. Measured so far: this volume with an annotation set by hand, and agent-sandbox's part in 0038.
- [ ] `mise install` through the sandbox's own proxy, which opens TLS. It worked through one that lets only the chart's hosts through and doesn't open TLS: four tools in 6 s, 24 MB.
- [ ] Codex in T3, in Paseo, a restart, and in T3 again, before and after the repair.
- [ ] A real model follows the project's instructions where they differ from the user's.

## 9. Ledger

**Forced**

| | by |
|---|---|
| Ordinary files | R5 |
| A note of what was put where, with both states during a change | O3 with O4; R2, as a disk can be full and a pod killed |
| Files and a script | O3, O4, O5; O6 |
| A ConfigMap, not annotations | R4 with a dozen skills |
| A projected volume | Kata |
| An object of its own | R4 with the costs written into `User`; least rights |
| The platform's three folders refused | R3: `.paseo` and `.t3` were tried; `.kaw` holds the note |
| The platform's settings where the user's files don't outrank them | R3 |
| "Run again" and "Use mine" stored nowhere | O4: a stored one would act again on what the sandbox did later |
| Each entry saved by itself | O8: two windows, or a phone |

**Chosen**, and could be otherwise:

- One copy per sandbox, so that one with the switch off doesn't show the setup.
- No merging; the sandbox's file stays until "Use mine".
- The typed name in `~/.gitconfig` wins over the Git account's.
- The script doesn't follow files. Nobody can know which it uses.
- Links as a kind of entry, not several paths per file, because a whole folder can be one.
- 10 seconds for the files at the start, and for a request that waits for a file. The files take under half a second; longer means that something is wrong, and the sandbox matters more.
- Codex's system-wide file is a link into `~/.kaw`, so agents can change it. It holds defaults that the user's own file outranks anyway; the notes move to a file of root's.
- No time limit for the script; 46 MB for a helper that stays; texts only.
- The names "My setup" and "Setup script".

**Deleted against the first plan:** the fields for git config and instructions; the git parser with its plain form and its table of forbidden settings; the search for passwords; four forms of the instructions for four agents, with limits of 8, 32 and 128 KB; the user's text in `managed-settings.d`, `requirements.toml`, `opencode.json` and omp's extension; the include in `/etc/gitconfig`. **Also gone:** T3's second Codex home.

**Lost against the first plan:** a broken git config isn't refused when saving, and the name of a Git account no longer wins on its server.

**Not taken:** an image per user, which would take a build service, a restart for each change, and still not fill the home, as the disk hides the image's.

## 10. Later: Nix

It works without root and without namespaces under both runtimes, if `/nix` is a folder of the sandbox's disk. Installing it and a first `home-manager switch` with three small packages took 7 min and 1.7 GB under gVisor, and 16 min 35 s and 2.0 GB under Kata with one CPU; a second one without changes 7 s, and 0.6 GB stay after `nix-collect-garbage -d`. That doesn't fit a sandbox per project.

It would take one more mount, `~/.nix-profile/bin` on the PATH, `releases.nixos.org` and `cache.nixos.org` in the list of hosts, `NIX_SSL_CERT_FILE` for the proxy, and a store that doesn't start empty in each sandbox.

## 11. Unsure

- **A small race:** a program that writes a file between the helper's look and its renaming loses what it wrote. The helper looks again right before, which makes the moment short, not zero.
- **Linked folders:** if the sandbox's own `~/.config` is a link to elsewhere, files of the setup go there too.
- **Codex's trust** covers the folders in `/workspace` and their worktrees. In a repository deeper down, or in a folder whose first chat comes before the helper has seen it, Codex still writes, and the file then stays behind.
- **A file taken out while the disk is full:** if the note can't be saved even then, the helper ends before there is room, and the same setup is turned on again, the file counts as deleted in the sandbox and isn't named. With the helper running it arrived.
- **Large setups in many sandboxes:** 900 KB times the sandboxes lie in etcd. Nobody has measured where that hurts.
- **More ways for a correct file to get past the platform**, such as hooks of Claude Code or omp's settings. Only the ones above were tried.
- **The clicks:** there are drawings only.
