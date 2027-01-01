# My setup: files for the home, and a script

Design for a user's own setup in their sandboxes (U1 to U6 of [spec.md](../spec.md)). Nothing here is built. Decision: [ADR 0046](../adr/0046-my-setup-is-files-and-a-script.md). It replaces a first draft with two texts and a way in for each agent, which was never merged.

Tried on 1 Jan 2027 with `workspace-second-ui:044aa41` (Claude Code 2.1.354, Codex 0.179.0, OpenCode 2.6.6, omp 19.8.8, mise 2026.12.10) in a container without rights, with the stand-in of `test/harness-requests` recording what agents send, and in two pods on the cluster, one under gVisor and one under Kata, each with a disk of its own. The helper was a throwaway prototype.

## 1. In short

- A setup is a **list of files for the home folder**, and **one script**. Neither the platform nor the page knows what a file is for.
- The sandbox's helper puts the files in place as ordinary files. **It only replaces or removes a file that is still exactly what it put there.** Everything else belongs to the sandbox and stays.
- Switched off means: the list is empty. So there is one mechanism for adding, changing, removing and switching off.
- The script runs in the background, once per version of the setup. Programs come from it: through mise, which is in the image, through Nix if the owner wants that, or anything else.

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

### Links or copies

Each program once with a link into a folder of root's, once with a copy:

| | Link into a read-only folder | Copy |
|---|---|---|
| `git config --global` | fails: `could not lock config file … Permission denied` | works |
| `codex mcp add`, `codex features enable` | fail, `Permission denied (os error 13)` | work |
| `omp config set`, `mise settings set`, `npm config set`, `claude plugin install` | fail | work |
| editors and scripts that write in place | fail | work |
| `sed -i`, which replaces by renaming | the link becomes a file, and no longer follows the setup | works |

So a file of the setup has to be an ordinary file (R5). Links **between** two files of the home work: `git`, all four agents and skills folders follow them.

### Who changes files without being asked

Four files were compared after several chats with all four agents in both interfaces. One was different: Codex adds `[projects."/workspace"] trust_level = "trusted"` to `~/.codex/config.toml` at its first chat in a folder. `~/.claude/settings.json`, `~/.claude/CLAUDE.md` and `~/.gitconfig` were as before. Other files weren't watched.

**Merging was tried and is left out.** `git merge-file` joins Codex's addition with a change of the setup. But where both sides added the same key at different places it reported no conflict and wrote a TOML file that no program can read. To notice that, the helper would have to know each format, against O1. See question 1.

### Agents

One text at `~/.claude/CLAUDE.md` and two links to it, `~/.codex/AGENTS.md` and `~/.omp/agent/AGENTS.md`. OpenCode reads Claude's file by itself. Skills in `~/.claude/skills`, and a link `~/.agents/skills` for Codex.

| | Claude Code | Codex | OpenCode | omp |
|---|---|---|---|---|
| Paseo: text and skill arrive, and a changed one in the next new chat | yes | yes | yes | yes |
| T3: the same | yes | **only without its second Codex home** | yes | yes |

**T3's second Codex home breaks without any setup.** `second-ui/box/setup.js` gives each account a `shadowHomePath`, a folder of links to `~/.codex`. Codex writes files of its own into it, and T3 refuses to start Codex when an entry that should be a link is a file: `Cannot create Codex shadow home entry '.sandbox_migration' … not a symlink`. A chat in T3, one in Paseo and a restart were enough, in a container; Codex then didn't start in T3 any more. Without `shadowHomePath` the same steps work, and both the text and its changes arrive. The accounts have their key in a variable, so the folder holds no sign-in we use.

### What a command of an agent sees

| Added while the sandbox runs | Claude Code | Codex | OpenCode | omp |
|---|---|---|---|---|
| a program in `~/.local/bin` or installed by mise | yes | yes | yes | yes |
| a variable in `~/.bashrc` | yes | yes | **no** | **no** |
| a program in `~/.nix-profile/bin` without a change of the image | no | in login shells | no | yes |

Tried in Paseo; in T3 Claude Code and omp gave the same.

### Delivery

Seconds from the answer of the cluster until a program in the pod read the new content:

| | gVisor | Kata |
|---|---|---|
| ConfigMap in a **projected** volume, and an annotation of the pod changed right after | 0.1 to 0.4 | 0.1 to 0.4 |
| the same with 900 KB | 0.3 | 0.2 |
| without the annotation | 25 and 38 | not measured |
| ConfigMap in a **`configMap`** volume | as projected | **the file is gone after the first change**, until the pod is made anew |

That an annotation makes the kubelet look at once is [documented](https://kubernetes.io/docs/tasks/configure-pod-container/configure-pod-configmap/). Kata shows a `configMap` volume as a copy of its own, whose link then leads nowhere; three pods, each time. The Git accounts' names for commits (`/etc/kaw/git`) are mounted that way today, so they would get lost under Kata when a Git account is changed in a running sandbox. That wasn't tried with a real account.

A dozen skills of six files each were 588 KB. The prototype wrote them in 0.4 s under gVisor and 0.7 s under Kata, and took them out in 0.6 s and 0.5 s.

### Programs

| | Result |
|---|---|
| `mise install` with four tools, only the chart's hosts reachable | 6 s, 24 MB. Again with nothing to do: 0.2 s |
| mise's list taken out again | its `rg` and `jq` give way to the image's |
| Nix with `/nix` as a folder of the sandbox's disk, no root, no namespaces, its own build sandbox off | works under both |
| Installing Nix and a first `home-manager switch` with three small packages | gVisor 7 min, 1.7 GB. Kata with one CPU 16 min 35 s, 2.0 GB. 46 s of each are a second attempt after a file in the way |
| The same again, nothing changed | 7 s and 6 s |
| after `nix-collect-garbage -d` | 0.6 GB |
| Hosts Nix needs beside the chart's | `releases.nixos.org`, `cache.nixos.org` |
| Home Manager and a file that is in the way | stops before changing anything: `Existing file … would be clobbered` |

Without a `/nix` folder a program of the Nix cache can't run, as its paths begin with `/nix/store`. nix-portable gets around that with namespaces or a tracer, both slower, and was not tried, since the folder is one line in the pod.

### The worst setup

Broken `.gitconfig`, `settings.json`, `config.toml`, `opencode.json`, mise and omp files, `exit 1` in every shell file, and programs called `node`, `sh`, `bash`, `env`, `git`, `t3`, `sed`, `sleep`, `setsid` in `~/.local/bin`:

- Paseo starts. T3 doesn't, because of `setsid` alone, which `second-ui/box/run` looks up on the user's PATH. With a full path there it starts too.
- A broken `~/.paseo/config.json` **ends the container at every start**. That is why the platform's three folders are refused.
- Broken files in `~/.t3` and `~/.kaw` stop neither server, but the accounts in T3 no longer follow.
- `[credential] helper =`, which `gh auth setup-git` writes into many people's `.gitconfig` for GitHub, switches the Git accounts off. The same helper passed as variables (`GIT_CONFIG_COUNT` and so on) comes after the user's file and works again; commands of all four agents have these variables.

**Correct files can be worse than broken ones.** With these, both interfaces, before and after:

| In the user's file | Today | With the platform's setting in a place that wins |
|---|---|---|
| `developer_instructions` in `~/.codex/config.toml` | the platform's notes are gone in Codex | both are there: the notes as `additional_developer_instructions` in `/etc/codex/requirements.toml` |
| `model_provider` and `sandbox_mode` there | accounts work, as they are named at each start | |
| `env.ANTHROPIC_BASE_URL` in `~/.claude/settings.json` | Claude Code goes there, and no account works | the account works: its variables also as `--settings FILE`, which outranks the user's file |
| `instructions` in OpenCode's file | the notes stay | |

An agent in the sandbox can write such a file today, so this is right also without a setup.

### How others do it

[GitHub Codespaces](https://docs.github.com/en/codespaces/setting-your-user-preferences/personalizing-github-codespaces-for-your-account), [Coder](https://coder.com/docs/user-guides/workspace-dotfiles.md), [Ona](https://ona.com/docs/ona/configuration/dotfiles/overview) (Gitpod) and [DevPod](https://devpod.sh/docs/developing-in-workspaces/dotfiles-in-a-workspace) all take a repository of files for the home and run one script from it. That is the same shape: files and a script. We take that, Gitpod's rule that existing files aren't overwritten, and Ona's that a script can't ask questions.

What none of their pages describes is taking a setup out again, and most use a changed one only in new environments. O3 and O5 ask for more, and that is what the record below is for.

- **chezmoi** asks before it overwrites a changed file, and leaves a file when its source is gone.
- **Home Manager** makes links into `/nix/store`, which fail as in the table above, stops at the first file in its way, and brings 2 GB.
- **stow** makes links.

All three can be used from the script. None can be the mechanism itself.

## 4. Design

### The invariant

> The helper writes or removes a path only if what is there is exactly what it last put there, or if nothing is there and it never put anything there.

For each path there are three states: **given** (what the helper last put there), **home** (what is there now) and **wanted** (what the setup says). Each can be "nothing".

| | What happens |
|---|---|
| home is given | home becomes wanted |
| home is something else, and wanted is still given | nothing; the sandbox has its own, and there is nothing new |
| home is something else, and wanted is new | home stays, and the page says so, with a button |

Everything asked for follows from this table, without a case of its own:

| Event | |
|---|---|
| The sandbox already has the file | it stays (given is nothing) |
| A program or an agent changed it | it stays from then on |
| It was deleted in the sandbox | it stays deleted |
| It was taken out of the setup, or the switch is off | it goes, if unchanged (wanted is nothing) |
| A disk is restored | the record is on the disk, so it goes on where it was |
| Several projects at once | they share one home and one helper |

What was given is kept in `~/.kaw/setup/given`, a copy of each file, and noted before the home is written, so that a crash in between leaves nothing unknown. Files are written beside and renamed. The helper begins after the platform has written its own files at the start, so those are in the home first and win.

"Use mine" on the page replaces the sandbox's file. The old one goes to `~/.kaw/setup/replaced`. The request names the content the user was told about (`seen`, a hash, or `deleted` where nothing is there); if it has changed since, nothing happens and the page asks again.

### The script

- Runs with bash as the sandbox's user, in the home, with the PATH agents have, after the files are in place. Nothing can be typed into it.
- **Once per version of the setup**, files included, as a list for mise or Home Manager is a file. So it must be able to run twice. A failed run isn't repeated by itself; "Run again" does.
- **The sandbox is usable meanwhile.** Programs are there when the script has installed them.
- **No time limit**, as no constraint names one. The page says since when it runs. A new version of the setup, or switching it off, ends it with everything it started.
- If the sandbox restarted while it ran, it isn't started again by itself, since the script may be why: too much memory restarts the sandbox. The page says so, with "Run again".
- The last 16 KB of its output are kept and shown as plain text.

### Nix

Not part of the mechanism, only made possible: `/nix` is one more folder of the sandbox's disk, `~/.nix-profile/bin` is on the PATH, and the two hosts are in the chart's list. The script installs and runs it. Question 2.

### An image per user

Not now. Somebody has to build it: a service with rights, a registry and its sign-in. Each change would be a build and a restart (O5). The image's own home is hidden by the disk, so files wouldn't come from it (R2). And it could be without the agents and the platform's start script (R3). An administrator can set an image per type of sandbox today.

### Stored

```yaml
kind: Setup                # new; one per User, with its name
spec:
  files:
    - {path: .claude/CLAUDE.md, content: "…"}
    - {path: .codex/AGENTS.md, link: .claude/CLAUDE.md}
    - {path: .local/bin/today, content: "…", executable: true}
  script: |
    mise install
---
kind: Workspace
spec:
  setup:                   # absent: off
    use: true
    run: 2                 # counts up with "Run again"
    replace: [{path: .codex/config.toml, seen: "3f9a…"}]   # "Use mine"
```

An object of its own, because `User` is written anew with every change of the costs, and because the gateway then needs no right to change a `User`, which also holds the budget. Nor does it need one for ConfigMaps, which set up the proxies.

Three kinds of entry, as in git: file, program, link. A link leads to another path of the home, file or folder, and is made relative.

**Size: 900 KB in all**, as written for the sandbox. That is what fits a ConfigMap, and the only limit.

### Refused when saving

| | Sentence |
|---|---|
| `.paseo`, `.t3`, `.kaw` and below, also as the end of a link | `~/.paseo belongs to the platform, so it can't be part of your setup.` |
| not below the home | `Files can only be in the home folder. Start the path with ~/.` |
| twice the same path, or a path below a file or link of the setup | `~/.agents/skills is a link here, so nothing can be put below it.` |
| not text | `This file isn't text. Let the script download it instead.` |
| too large | `Your setup is too large: 1.1 MB, and 900 KB fit. Let the script download what is large.` |

The first line is the one list in this design. It names our folders, not the user's tools: it grows when we add a server, never when a user finds a new program.

### API

As the accounts' part: only for the signed-in user, never reachable from a sandbox.

- `GET /.kaw/api/v1/setup`: `{"files": […], "script": "…", "version": "…", "example": […]}`. `example` is the starting point for instructions, one file of the gateway, so that both interfaces offer the same.
- `PUT` the same replaces it. 409 `conflict`: `Your setup was changed in another window. Copy your text, then reload the page.` 400 `invalid` with `path` and a sentence from above. 503 `unavailable`: `Your setup can't be saved yet: the administrator has to update the platform's CRDs.`
- `POST workspaces` takes `"useSetup"`, on if left out, also when restoring. `PATCH workspaces/{name}` takes `"setup": {"use"?, "run"?, "replace"?}`.
- `GET workspaces/{name}/setup` asks the sandbox, as for projects, and stores nothing:

```json
{"state": "ready",
 "kept": [{"path": ".codex/config.toml", "why": "changed", "seen": "3f9a…"}],
 "script": {"state": "failed", "since": "…", "seconds": 4, "output": "…"}}
```

`state` is `ready`, `arriving`, `stopped`, `restart` (a pod from before), `unable` (an old image) or `full` (no space). `why` is `there`, `changed`, `deleted` or `blocked` (something else is in the way, such as a file where a folder is needed). The script's is `running`, `done`, `failed`, `stopped` or `interrupted`. Unknown words and paths with control characters are dropped.

### Into the sandbox

1. The controller writes the ConfigMap `<sandbox>-setup` with one key, `setup.json`: files, script, run, replace and a version. With the switch off, files and script are empty.
2. Then it puts the version into an annotation of the pod, as [0038](../adr/0038-running-sandboxes-follow-the-accounts.md) does, which makes the kubelet look at once. If that is late, the file still comes within about a minute.
3. The pod shows it in `/etc/kaw/setup`, read-only, through a projected volume.
4. `projects.js`, the helper that already answers on port 3775, also follows this file and answers for it. It then stays while the setup is on: 46 MB.

A copy per sandbox, and not one ConfigMap per user, because a sandbox with the switch off must not show the setup.

### For both interfaces

Page **My setup** in the settings, after Accounts: the list of files with "Add file" and "Add link", a file's own page with path, content and "Can be run as a program", and the script with its last run in each sandbox. Each page saves at once what is on it. A text that wasn't saved stays.

- `Your own files, in the home folder of every sandbox where “Use my setup” is on, and a script that installs your programs. New chats and commands use a change within seconds. An open chat keeps what it started with.`
- `Agents can read all of it. Don't put passwords or tokens here.`
- With nothing there: `Nothing here yet. Your sandboxes stay as they are.` and the button `Start with instructions for all agents`. It adds one file and three links, which the user can change like any other. That is how O7 is met **without the platform knowing an agent**: a fifth agent is one more link, which the user can add.

Switch **Use my setup** on every sandbox's card and under "More options" of New project, in New sandbox and in Restore. Below it only what needs attention:

| | Sentence | Button |
|---|---|---|
| kept, `changed` | `~/.codex/config.toml was changed in blog, so it stays as it is there.` | Use mine |
| kept, `there` | `blog already had its own ~/.npmrc, so yours isn't used there.` | Use mine |
| kept, `deleted` | `~/.local/bin/today was deleted in blog, so it stays away.` | Use mine |
| kept, `blocked` | `~/.foo/a can't be put into blog, because ~/.foo is a file there.` | |
| kept, switch off | `~/.codex/config.toml was changed in blog, so it is still there.` | Remove |
| script `failed` | `Your setup script failed in notes.` | Show |
| script `interrupted` | `notes restarted while your setup script ran. It may need too much memory.` | Run again |
| script `running` | `Your setup script has been running in notes for 4 minutes.` | Show |
| `restart` | `notes gets your setup after a restart.` | Restart |
| `unable` | `The image of notes is too old for this. Ask your administrator to update it.` | |
| `full` | `The disk of notes is full, so your files didn't arrive.` | Add disk space |
| just switched off, with a script | `Your files were taken out. What your script installed is still there.` | |

More than two kept files are one line, `5 files stay as they are in blog.`, with "Show".

### Not supported

| | What the user reads |
|---|---|
| Taking out what the script installed | `What it installs stays when you turn the setup off.` |
| Variables for all agents | in the help: `Variables in ~/.bashrc reach terminals, Claude and Codex, but not every agent. A program in ~/.local/bin reaches all.` |
| Secrets | `Don't put passwords or tokens here.` |
| Open chats | `An open chat keeps what it started with.` |
| Binary or large files, system packages | the sentences above; there is no root |
| Following a repository | the script can clone one the sandbox reaches; it is fetched again when the setup changes or with "Run again" |

## 5. When something goes wrong

| | |
|---|---|
| A file breaks a program | Correct it on the page; it is replaced within seconds. Or switch the setup off |
| A program changed the broken file | "Use mine", or "Remove" when switched off |
| A file breaks a server of the platform | Refused where we know it can: the three folders. Otherwise switch off and restart; page, switch and restart don't need the sandbox |
| The script, or an agent, breaks `~/.paseo/config.json` | No check at saving can see that, and switching off doesn't repair it. So the start puts an unreadable one aside and begins with a new one (step 0) |
| The script hangs or uses all memory | Switch off, or change it. It isn't repeated after a restart |
| The disk is full | Files can't arrive, but still go. "Add disk space" |
| The helper itself ends | It is started again, and the record is on the disk |
| The user's `.gitconfig` is broken | git says so in every command, and goes on once it is corrected. The platform's own clone of a new project doesn't read it (`GIT_CONFIG_GLOBAL=/dev/null`), as the first clone of a sandbox doesn't today |

**Where the constraints don't fit together:**

- **O3 and O6.** What a script did can't be undone. Only files come out again.
- **O3 and O4.** A file that the sandbox changed is both the user's setup and the sandbox's own. It stays, and is named.
- **O1 and R3.** Whatever can set up every tool can also break one. Servers, accounts and the platform's notes withstood every setup tried, with the repairs of step 0; an agent or git may not until the file is corrected. What nobody thought of can still get through, and then the switch is the way out. The first draft prevented more by forbidding settings of git, and would have needed such a list for each tool.

## 6. Safety

- **Agents can read all of it**, and the script's output. The page says so.
- **No agent can change it.** The stored setup is behind the user API, the file in the sandbox belongs to the kubelet. An agent can change the files in its own home, as today, and lie about the state of its own sandbox. What it says is shown as text, and only known words choose a sentence.
- **Nothing new can run.** Files and script have the rights an agent has: same user, same proxy, no root.
- **A setup reaches all sandboxes of its user.** Whoever can use the user's browser session can already start agents in them.
- **Two more hosts with Nix.** `cache.nixos.org` and `releases.nixos.org` only give out files.
- The gateway gets `get`, `create` and `patch` for `setups`, nothing else new.

## 7. Work

| Step | Files | Tests |
|---|---|---|
| 0. Repairs that are right without a setup too | `second-ui/box/setup.js`: no `shadowHomePath`, and `--settings` for Claude Code; `image/litellm-setup.js`: the same `--settings`; `image/Dockerfile`: Codex's notes in `requirements.toml`; `second-ui/box/run`: `/usr/bin/setsid`; `image/paseo-setup.js`, `entrypoint.sh` and `setup.js`: an unreadable settings file is put aside; `internal/render/sandbox.go`: the Git accounts' ConfigMap as a projected volume | `second-ui/box/test.sh`: Codex in T3, Paseo, restart, T3; a chat changes between two accounts; a wrong `setsid` in the home. `image/test.sh`: start with broken files in the three folders; notes and account with the files of the second table above |
| 1. Kind and fields | `api/v1alpha1/setup_types.go`, `workspace_types.go`, CRDs in chart and `config`, roles | envtest: 900 KB fit, the gateway can write `setups` and still no `users` |
| 2. Controller | `internal/render/setup.go`, `sandbox.go`, `internal/controller/reconciler.go` | a change reaches only the owner's sandboxes, and the pod stays; off gives an empty list; ConfigMap before annotation |
| 3. Gateway | `internal/gateway/setup.go`, `api.go`, `docs/user-api.md` | every refusal; two windows; another user's setup; unknown words from a sandbox |
| 4. Helper | `image/setup.js`, called by `projects.js`, `projects.sh`, `entrypoint.sh` (git's helpers as variables) | `image/setup-test.sh`: each line of the tables in section 4; a break after every write; the script failing, hanging, asking, writing 50 MB; the worst setup of section 3, in which both servers must start |
| 5. Agents | `test/harness-requests/my-setup.sh` | the example reaches all four agents in both interfaces, and a change the next chat. Runs before a new version of an agent is published |
| 6. Paseo | `plugin/client/setup.tsx`, `sandboxes.tsx`, `dialogs.tsx`, `new-project.tsx` | `test/plugin-ui.py`, computer and phone |
| 7. T3 | `second-ui/web/package/Setup.tsx`, its route, `Sandboxes.tsx`, `SandboxDialogs.tsx`, `newProject.tsx` | `test/second-ui-pages.py` |
| 8. Nix, if wanted | `sandbox.go` (one mount), `image/Dockerfile` (PATH), `values.yaml` (two hosts) | on the cluster only, as it takes minutes |

0 can go at once. 1 comes before 2 and 3; 4 needs only the form of `setup.json`; 6 and 7 need the API. Running sandboxes get the volume at their next restart.

## 8. To check on the cluster

- [ ] The whole way, from "Save" to a new chat, with the real controller and agent-sandbox, under gVisor and Kata: below 10 s with 900 KB. Measured so far: this volume with an annotation set by hand, and agent-sandbox's part in 0038.
- [ ] A script that uses too much memory: the sandbox comes back, and the script isn't started again.
- [ ] `mise install` and Nix through the sandbox's own proxy, which opens TLS. They went through one that doesn't. Nix needs `NIX_SSL_CERT_FILE`.
- [ ] Under Kata, a real Git account changed while the sandbox runs: `/etc/kaw/git/config` is there before and after the repair.
- [ ] Codex in T3, in Paseo, a restart, and in T3 again, before and after the repair.
- [ ] Nix on a node without AVX2.
- [ ] A real model follows the project's instructions where they differ from the user's.

## 9. Ledger

**Forced**

| | by |
|---|---|
| Ordinary files, not links into a read-only folder | R5 |
| A record of what was given | O3 with O4 |
| The sandbox's own changes stay | O4 |
| A script beside the files | O6; and files beside the script: O3, O4, O5 |
| A ConfigMap and not annotations | R4 with a dozen skills |
| A projected volume | Kata |
| A copy per sandbox | O3 |
| An object of its own | R4 with the costs written into `User`; least rights |
| The platform's three folders refused | R3: `.paseo` ends the container; `.t3` stops the accounts following there; `.kaw` holds the record |
| The notes in Codex's requirements, and Claude Code's account as `--settings` | R3, tried |
| git's helpers also as variables | R3, tried |
| The script isn't repeated after a restart that broke it off | R3 |

**Chosen**, and could be otherwise: no merging (question 1); the script runs again when only a file changed; links as a kind of entry, and not several paths per file, because a whole folder can be one; no time limit; 46 MB for a helper that stays; `git clone` of the platform without the user's git config; "My setup" and "Setup script" as names; texts only.

**Deleted against the first draft:** the two fields for git config and instructions; the git parser with its plain form and its table of forbidden settings; the search for passwords; the four forms of the instructions for four agents, with their limits of 8, 32 and 128 KB; the link in `managed-settings.d`, the user's text in `requirements.toml`, the line in `opencode.json` and in omp's extension; the include in `/etc/gitconfig`. **Also gone:** T3's second Codex home.

**Lost against the first draft:** a broken git config isn't refused when saving. And a name typed in `~/.gitconfig` now wins over the name of a Git account (question 3).

## 10. Questions for the owner

1. **May a file that a program changed by itself stay behind?** This will happen with `~/.codex/config.toml` in every sandbox where Codex has run: a later change of yours doesn't arrive there until you press "Use mine". Recommended: yes. Joining both versions works nearly always, but can write a file that Codex can't read, and nobody would know why.
2. **Should Nix be possible?** It costs one line in the pod, two more allowed hosts, and for who uses it 7 to 17 minutes and about 2 GB in each new sandbox. Recommended: yes, as the last step; and mise is what the example shows, with 6 seconds for four tools.
3. **Whose name is on commits if you type one in `~/.gitconfig` and the sandbox has a Git account?** Recommended: the typed one, since that is how git works everywhere, and a project can set its own. The danger is a private address on commits at work. git can choose by server itself (`includeIf "hasconfig:remote.*.url:…"`).

## 11. Unsure

- **A small race:** a program that writes a file in the moment between the helper's look and its renaming loses what it wrote. The helper looks again right before, which makes the moment short, not zero.
- **Linked folders:** if the sandbox's own `~/.config` is a link to elsewhere, files of the setup go there too.
- **Codex in T3 without the second home:** whether a chat can still change between two accounts was not tried.
- **Large setups in many sandboxes:** 900 KB times the sandboxes lie in etcd and in the controller's memory. Nobody has measured where that hurts.
- **A file that Claude Code writes all the time**, such as its `.claude.json`, is a poor file for a setup: it stays behind after the first chat. The page doesn't warn of it.
- **Running the script again after each saved file** may annoy someone who edits five files in a row: each save ends the run before and starts a new one.
- **More ways for a correct file to get past the platform**, such as in omp's settings, hooks of Claude Code or a `.npmrc`. Only the four above were tried.
- **The clicks:** there are drawings only.
