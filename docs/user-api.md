# User API

Served by the gateway under `/.kaw/api/v1/`, JSON only. The caller is the signed-in user; no request names an owner. See [ADR 0017](adr/0017-one-front-door-and-one-api.md).

| Request | Meaning |
| --- | --- |
| `GET me` | `{"name", "csrf", "cost"?: {"spend", "budget"}}`; also sets the CSRF cookie |
| `GET options` | `{"profiles": [{"name", "storage"}], "grants": [{"name", "hosts"}], "maxNameLength"}`, only what the caller may use; never secret names |
| `GET workspaces` | `{"workspaces": [Workspace]}`, only the caller's; on the second interface's host also `"boxes"`, the address of its sandboxes' host ([ADR 0040](adr/0040-a-second-frontend-beside-paseo.md)) |
| `POST workspaces` | creates one: `{"name", "repository"?: {"url", "ref"?}, "profile"?, "storage"?, "grants"?, "gitServers"?, "gitAccounts"?, "useSetup"?, "project"?, "restore"?}`, answers 201 with the Workspace |
| `GET workspaces/{name}` | one Workspace |
| `PATCH workspaces/{name}` | `{"powerState"?, "storage"?, "grants"?, "gitServers"?, "gitAccounts"?, "useSetup"?}` |
| `DELETE workspaces/{name}` | 202 with `{"volume"}`, the volume that stays |
| `…/workspaces/{name}/projects` | projects made in the sandbox with the browser closed: asking for one, their state, retrying; see [projects-api.md](research/projects-api.md) |
| `GET setup` | the caller's own files and script; see [My setup](#my-setup) |
| `PUT setup/file` | `{"path", "from"?, "version"?, "content" or "link", "executable"?}`, one file or link |
| `DELETE setup/file?path=…&version=…` | |
| `PUT setup/script` | `{"content", "version"?}` |
| `GET workspaces/{name}/setup` | what the sandbox says about the setup in it |
| `POST workspaces/{name}/setup/run` | `{"version"}`: runs the script there |
| `POST workspaces/{name}/setup/replace` | `{"path", "seen"}`: puts the user's file in place of the sandbox's |
| `GET disks` | `{"disks": [{"name", "storage", "createdAt", "deletesAt"?, "repository"?: {"url", "ref"?}, "useSetup"}]}`, the caller's kept disks |
| `DELETE disks/{name}` | 202; the disk is deleted shortly after, for good |
| `POST git/check` | `{"url"}`, answers `{"host", "state", "to"?}`; see [Git servers](#git-servers) |
| `GET accounts` | `{"enabled", "providers", "accounts": [Account], "restartNeeded": [name], "signIn"?: [provider], "git"?: {"signIn", "accounts": [GitAccount]}}`, only the caller's; never a secret |
| `GET accounts/git/repositories?query=…` | what the caller's Git accounts find; see [Git accounts](#git-accounts) |
| `POST accounts/test` | `{"provider", "key", "model"?}` or `{"id", "model"?}`; answers `{"result", "message"}` |
| `POST accounts` | `{"provider", "key", "label"?, "models"?, "harnesses"?}`, answers 201 with the Account; for a Git server see [Git accounts](#git-accounts) |
| `PATCH accounts/{id}` | `{"label"?, "models"?, "harnesses"?}`, answers 200 with the Account |
| `PUT accounts/{id}/key` | `{"key"}`, answers 200 with the Account |
| `DELETE accounts/{id}` | 202 with `{}` |
| `POST accounts/sign-in` | `{"provider", "label"?}` (no `label` for `github`) for a new account or `{"provider", "account"}` for a new token of one; answers a SignIn |
| `POST accounts/sign-in/state` | `{"id"}`, answers a SignIn |
| `POST accounts/sign-in/code` | `{"id", "code"}`, answers a SignIn |
| `POST accounts/sign-in/cancel` | `{"id"}`, answers a SignIn |

`Workspace`: `{"name", "repository", "profile", "storage", "grants", "gitServers", "gitAccounts", "powerState", "phase", "message", "serverID", "createdAt", "projects", "useSetup", "setup"?, "repositoryMissing"?, "restartNeeded"?, "secondUI"?, "waitsForRoom"?, "cost"?: {"spend", "budget"}}`. `secondUI` is `"restart"` for a running sandbox from before the second interface was switched on for it: it gets the interface at its next stop and start. It is absent where that isn't so: the sandbox has it, is off, or its profile has no image for it, or the interface is off. It says nothing about whether the server in the sandbox answers yet. `waitsForRoom`: a quota or the cluster has no room for it yet; `message` says which, and it is tried again by itself.

## My setup

Files for the home folder of the caller's sandboxes, and a script
([ADR 0046](adr/0046-my-setup-is-files-and-a-script.md), [design](research/my-files.md); between
platform and sandbox: [setup-api.md](research/setup-api.md)). Only for the signed-in user: a key,
a token or a sandbox reaches none of it.

### Which sandboxes

`useSetup` of a Workspace says whether it gets the setup. `POST workspaces` without it means on;
a restored one without it gets what it last had, which `GET disks` shows, and a disk from before
has none. `PATCH` changes it. `"setup"` of a running Workspace with `useSetup` is `"restart"`
(the pod is from before: stop and start it) or `"image"` (its image is too old), else absent.

### Reading and saving

`GET setup` answers:

```json
{"version": "9b1c0d…", "size": 1234, "limit": 900000,
 "example": "# About me…",
 "files": [{"path": ".claude/CLAUDE.md", "content": "…", "executable"?: true, "version": "…", "changedAt": "…"},
           {"path": ".codex/AGENTS.md", "link": ".claude/CLAUDE.md", "version": "…", "changedAt": "…"}],
 "script"?: {"content": "…", "version": "…", "changedAt": "…"}}
```

Files are sorted by path. Paths are below the home and have no `~/`; requests may write it.
`size` and `limit` are in bytes, as written for the sandbox. `example` is a start for the
instructions. The page adds it as `.claude/CLAUDE.md`, with links at `.codex/AGENTS.md` and
`.omp/agent/AGENTS.md` to it, and at `.agents/skills` to `.claude/skills`.

- `version` of a file or the script stands for its content (for a file also `link` and
  `executable`). `version` of the setup stands for all of it, and changes with every change.
- `PUT setup/file` without `version` adds: there must be nothing at `path`. With `version` it
  changes the file at `path`, or, with `from`, the one at `from`, which moves to `path`. Give
  `content` (may be `""`) or `link`, and `executable` with `content`.
- `PUT setup/script` works the same, for the one script. `"content": ""` removes it.
- `DELETE setup/file` needs the file's `version`; one that is gone already is no error.
- They answer `{"version", "size", "file"?: {"path", "version", "changedAt"}, "script"?:
  {"version", "changedAt"}}`: `version` and `size` of the setup, and what was saved.
- Each entry is saved by itself. Only a change of the same one in another window is a 409.
- The two `PUT`s may be 2 MB long, other requests 16 KB.

| Status, `code` | `message` | `field` |
| --- | --- | --- |
| 400 `invalid` | ~/.paseo belongs to the platform, so it can't be part of your setup. (`.paseo`, `.t3`, `.kaw` and below, in any case or form) | `path`, `link` |
| 400 `invalid` | Files can only be in the home folder. Start the path with ~/. | `path`, `link` |
| 400 `invalid` | This isn't a file name. (empty, `.` or empty segment, a slash at the end, control or invisible characters) | `path`, `link` |
| 400 `invalid` | This path is too long: use at most 200 bytes. | `path`, `link` |
| 400 `invalid` | A link can't lead to itself. | `link` |
| 400 `invalid` | ~/PATH is a link here, so nothing can be put below it. (or "a file here") | `path` |
| 400 `invalid` | Your setup has files below ~/PATH, so it can't be a file or a link. | `path` |
| 400 `invalid` | This file isn't text. Let the script download it instead. | `content` |
| 400 `invalid` | Your setup is too large: 1.1 MB, and 900 KB fit. Let the script download what is large. | |
| 413 `invalid` | Your setup is too large: 900 KB fit. Let the script download what is large. (the request itself is too long) | |
| 400 `invalid` | Your setup has too many files: 200 fit, with paths of 16 KB together. | |
| 400 `invalid` | `content` and `link` both or neither, `executable` with a link, `from` without `version` | |
| 409 `conflict` | This file was changed in another window. Copy your text, then reload the page. | |
| 409 `conflict` | The script was changed in another window. Copy your text, then reload the page. | |
| 409 `conflict` | Your setup already has ~/PATH. | `path` |
| 503 `unavailable` | Your setup can't be saved yet: the administrator has to update the platform's CRDs. (also `PATCH` and `POST workspaces` with `useSetup`) | |
| 503 `unavailable` | Your setup can't be saved right now. Try again in a moment. | |

A saved change reaches the sandboxes that run within seconds, without a restart.

### In a sandbox

`GET workspaces/{name}/setup` asks the sandbox, for at most 5 s, and stores nothing:

```json
{"answered": true, "version": "9b1c0d…", "full": false,
 "kept": [{"path": ".claude/settings.json", "why": "changed", "seen": "3f9a…"}],
 "script"?: {"state": "failed", "since": "2027-01-01T12:00:00Z", "seconds": 4, "output": "…"},
 "problem"?: "restart"}
```

- `answered` is false when there is nothing to tell: the sandbox is off, starting or doesn't
  answer, or it has the switch off and nothing left in it. The other fields are then empty.
- `problem` is as `setup` of the Workspace, and `answered` is false with it.
- `version` is the setup the sandbox has applied. `why` and `state` are as in
  [setup-api.md](research/setup-api.md#the-answer). `killed` includes a run that a restart for
  lack of memory ended.
- `kept`, `output` and the other words come **from the sandbox and are untrusted**: show them as
  text only, never as markup or a link.

`POST …/setup/run` takes `{"version"}` of the setup (`GET setup`, or the answer to a save). The
sandbox may not have it yet; the gateway tries for up to 10 s. `POST …/setup/replace` takes
`path` and `seen` of an entry of `kept`. Both are done once, stored nowhere, and answer as the
`GET` above.

| Status, `code` | `message` |
| --- | --- |
| 404 `not_found` | there is no such file in your setup (`replace`: neither in the setup nor kept there) |
| 409 `conflict` | Your setup was changed in another window. Reload the page. (`run` of an older version) |
| 409 `conflict` | Use my setup is off in SANDBOX. (`run`) |
| 409 `conflict` | SANDBOX is stopped. It gets your setup when it starts. |
| 409 `conflict` | SANDBOX gets your setup after a restart. |
| 409 `conflict` | The image of SANDBOX is too old for this. Ask your administrator to update it. |
| 409 `conflict` | SANDBOX doesn't have your latest change yet, so the script wasn't run. Try again in a moment. |
| 409 `conflict` | It changed again in SANDBOX, so nothing was done. Look again. |
| 503 `unavailable` | SANDBOX doesn't answer right now, so nothing was changed. Try again in a moment. |

## Git servers

A user opens a public Git server for one sandbox by naming it, and needs no account
([ADR 0035](adr/0035-git-servers-and-accounts-per-sandbox.md)). There is no other way: no
request from a sandbox or a home server writes this.

- `gitServers` is a list of names such as `codeberg.org`, written whole like `grants`, at most 20.
  Its projects may clone and fetch from them, on port 443, and nothing else: no push, no API, no
  web pages, no git LFS. A change replaces the sandbox's proxy, not the sandbox: running
  connections end.
- `invalid`: an IP address, a name without a dot or ending in `.local`, `.internal` or `.svc`, the
  platform's own name, a user name or `ssh://` or `git@`, and another port than 443. A server the
  administrator lists (`accounts.gitServers` in the chart) is accepted, with its port if it isn't
  443. A host the profile or a grant reaches anyway is left out of the list.
- Names that lead to private addresses stay closed, whatever is listed here: the proxy checks the
  address of each connection.
- `POST workspaces` with a `repository` adds its host, unless profile or grants reach it: whoever
  creates a sandbox with a repository has typed its address.
- The list is not remembered with a kept disk: send it again when restoring. Only the host of the
  disk's `repository` is opened again by itself.

`POST git/check` with `{"url": "https://HOST/PATH"}` looks at a repository without a login, for
what a page says about it. It opens nothing. It needs `accounts.enabled`; without, it is
`not_found`. More than 30 a minute is 429 with the code `forbidden`.

| `state` | When |
| --- | --- |
| `open` | it can be read without a login |
| `login` | private, or not there: servers don't say which |
| `private` | the name leads to a private address and isn't listed |
| `moved` | the server redirects to another one, `to` |
| `unreachable` | no answer, or anything else |

## Git accounts

An account on a Git server, which the caller's sandboxes can use once it is chosen for them
([ADR 0035](adr/0035-git-servers-and-accounts-per-sandbox.md)). No sandbox ever sees its token.
They need `accounts.enabled`.

`GitAccount`: `{"id", "kind", "server", "login", "pasted", "signInNeeded", "createdAt"}`. `kind`
is `github`, `forgejo` (also Gitea, untested) or `git` (any other server, GitLab too: clone and
push, no search, no name for commits). `server` is `https://HOST[:PORT]`. `signInNeeded`: the
server refused the token the last time it was searched; a new token clears it.

- `POST accounts` with `{"provider": "github", "key"}` or `{"provider": "git", "server",
  "key", "username"?}`, answers 201 with the GitAccount. The server is asked before anything is
  stored: whether it is Forgejo, whose token it is and whether it has the permissions (`repo`
  for a classic GitHub token; `user: Read` and `repository: Read and write` for Forgejo). A
  server that is neither needs `username`. `server` takes the same names as `gitServers`.
- An error names the field where one is wrong or missing: `{"error": {"code", "message",
  "field"?}}` with `field` `key`, `server` or `username`.
- `PUT accounts/{id}/key` replaces the token, and refuses one of another login (`conflict`).
  `PATCH` and `accounts/test` are `invalid` for a GitAccount. `DELETE` removes it: the proxies of
  the sandboxes that had it are replaced.
- The same login on the same server twice is `conflict`. Git accounts count towards the 10.
- `gitAccounts` of a Workspace is a list of ids, written whole, at most 8 and one per server
  (`conflict`), none by default and not remembered with a kept disk. A grant that sets
  `GH_TOKEN` or `GITHUB_TOKEN` and a GitHub account exclude each other (`invalid`). Removed
  accounts are left out of the answers. A change replaces the sandbox's proxy, not the sandbox;
  one from before this needs a restart once (`restartNeeded`).

### Search

`GET accounts/git/repositories?query=…` asks all GitHub and Forgejo accounts at once:
`{"repositories": [{"id", "account", "nameWithOwner", "description", "visibility", "updatedAt",
"cloneUrl", "canPush"}], "problems": [{"account", "code", "text"}]}`, private ones first, then by
date, at most 30. A repository that two accounts find is one, with the account that may push.
Without `query` the accounts' own repositories are listed. `problems` says why an account found
nothing: `conflict` (the token isn't accepted), `forbidden`, `limited`, `invalid` or
`unavailable`; a server's own words are never passed on. `query` is at most 256 characters and is
not logged. More than 15 a minute is 429 with the code `forbidden`.

## Accounts

A subscription or API key that all the caller's sandboxes use through LiteLLM, without seeing it
([ADR 0031](adr/0031-accounts-belong-to-users-litellm-uses-them.md)).

`Account`: `{"id", "provider", "label", "models": [name], "harnesses": [harness], "billing", "phase", "message", "createdAt", "cost"?: {"spend"}}`.

- `enabled` is false, and the lists are empty, where the installation has no accounts; the other
  requests are then `not_found`.
- `providers`: `[{"id", "label", "billing", "models", "harnesses", "defaultHarnesses"}]`.
  `models` are the suggested ones and `harnesses` the allowed ones.

  | `id` | What `key` is | Allowed harnesses (default) |
  |---|---|---|
  | `claude` | what `claude setup-token` prints, `sk-ant-oat…` (refused for every other provider) | `claude` |
  | `anthropic` | an API key | `claude`, `codex`, `opencode`, `omp` (`claude`, `opencode`, `omp`) |
  | `openai` | an API key | `claude`, `codex`, `opencode`, `omp` (`codex`, `opencode`, `omp`) |
  | `deepseek`, `openrouter` | an API key | `claude`, `codex`, `opencode`, `omp` (`opencode`, `omp`) |

- `label` is 1 to 64 characters, the provider's label if left out. `models` are 1 to 10 of the
  vendor's names, the suggested ones if left out. `harnesses: []` stores an account without
  offering it.
- A value starting with `os.environ/` or `oidc/`, or holding control characters, is `invalid`:
  LiteLLM would resolve it itself. A key is 8 to 512 printable ASCII characters without spaces.
- A user has at most 10 accounts; more is `forbidden`.
- `billing` is `vendor` (an API key: the vendor bills the user) or `plan` (covered by the
  subscription). `cost.spend` is in dollars at list prices, since the account was added, across
  all sandboxes including deleted ones, about a minute late. With `plan` it is what the use would
  have cost. It never counts against a budget. It is lost with LiteLLM's database.
- `phase` is `Pending` until LiteLLM has the models, `Ready`, or `Failed`, with `message`. A
  `Ready` account's `message` may say that no price is known for a model, whose use counts as $0.
- `result` of a test is `ok`, `refused`, `unreachable`, `unknown_model` or `failed`, with a
  `message` to show. A test is one tiny request that the vendor bills. More than 5 a minute is
  429 with the code `forbidden`. Adding an account does not test it. Without `model`, the
  provider's cheapest one is called.
- Running sandboxes follow the accounts within seconds, and running answers go on
  ([ADR 0038](adr/0038-running-sandboxes-follow-the-accounts.md)). `restartNeeded` names those
  that can't, as their image is older: they get the changes at their next stop and start; a
  `Workspace` says it with `restartNeeded: true`. A replaced key applies at once.
- Errors about a body never repeat it: they say `bad request body` or what a field must be.

### Signing in

Instead of pasting a token, where `GET accounts` names the provider in `signIn`
([ADR 0032](adr/0032-a-sign-in-service-makes-account-tokens.md),
[design](research/account-sign-in.md)). Elsewhere these requests are `not_found`.

`SignIn`: `{"id", "state", "link"?, "codeRefused"?, "account"?, "message"?}`.

- `state` is `starting`, `waiting` (open `link`, sign in and send the code of that page),
  `checking`, `done` (`account` names the account) or `failed` (`message` says why). Ask for the
  state about once a second or two.
- `codeRefused` with `waiting`: the code didn't work; `link` may be a new one.
- A user has one sign-in at a time: a new start ends the earlier one. It ends after 15 minutes,
  and is forgotten 5 minutes after its end, or when the service restarts: `not_found`.
- Once the vendor gave the token, `cancel` and a new start wait until it is stored, and the
  answer can be `done`.
- A start is refused like an add: another provider, another user's account (`not_found`) or one
  of another provider, or as many accounts as one user may have (`forbidden`). Too many
  sign-ins at once, on the whole installation, is `unavailable`.
- A code is one line of at most 2048 visible characters.
- For `github` the answer while `waiting` also has `userCode`: the user opens `link`, types it
  there, and nothing is sent back (`sign-in/code` is `invalid`). A sign-in that would end by
  itself is refused: GitHub is asked for a token that lasts.

- Changes need the header `X-Kaw-CSRF` with the value from `me`, the matching cookie, and a same-origin request.
- Errors are `{"error": {"code", "message"}}` with codes `invalid`, `not_found`, `conflict`, `forbidden`, `unavailable`. Another user's sandbox is `not_found`.
- Names are each user's own: two users can have a sandbox of the same name, and nobody learns of another's ([ADR 0026](adr/0026-names-per-user.md)). A new name is a DNS label starting with a letter, at most 25 characters (fewer in a namespace of more than 20), not ending in `-proxy` or starting with `home-`. A name the caller's sandbox has is `conflict`.
- The `Workspace` object is called `<name>-<six hex digits of the owner>`; `kubectl` and `kaw` use that. The volume in the answer to `DELETE` is named after the object. Objects from before, without the digits, keep working, and so do their disks.
- `deletesAt` of a kept disk is when it is deleted for good, in UTC. It is absent where disks are kept for ever. It can move later, and closer only if the administrator lowers the number of days, then never to less than a day away. Restoring the disk stops it; a later deletion of the sandbox counts from the start. `GET options` has `keptDiskDays`, the number of days, absent where disks are kept for ever.
- A kept disk is the volume of a deleted sandbox; `name` is the sandbox's. Until it is deleted, no new sandbox can use the name. It is listed until it is gone, which can take as long as the sandbox's pod takes to stop. Volumes from before their owner was recorded, whose sandbox was already gone, are not listed: an administrator removes them.
- `DELETE disks/{name}` for a disk that is not the caller's is `not_found`; for the disk of one of the caller's sandboxes, also one still being restored, `conflict`.
- A sandbox without a `repository` starts with an empty `/workspace`: projects are added in Paseo.
- `repositoryMissing: true` in a `Workspace`: its last start could not clone the repository, and its folder is empty. It stays until the next start.
- `POST workspaces` without `restore` for the name of one's own kept disk is `conflict`.
- `"restore": true` makes a sandbox from the caller's kept disk of that name, with its files. `repository` and `storage` come from the disk and may be left out; another repository or a smaller size is `invalid`. Profile, grants, `gitServers` and `gitAccounts` are not remembered: send them again. Without such a disk it is `not_found`, and `conflict` while the caller has a sandbox of that name.
- A repository that can't be cloned at the start, such as a private one, doesn't keep the sandbox from starting; `message` says so. Each start tries again while the folder has no `.git`: with a Git account chosen under Access, a restart clones it.
- A profile or grant can be limited to groups; using one without being in them is `forbidden`. Existing sandboxes keep what they have.
- An installation can limit each user's number of sandboxes and total storage, kept disks included. What would exceed a limit is `forbidden`, with the reason in `message`: creating, restoring and growing a volume. A restore doesn't count its disk twice. Storage of a sandbox deleted a moment ago can be missing from the count until its disk is listed.
- `cost` is there with [LiteLLM](../charts/kube-agent-workspaces/README.md#model-costs), in dollars as strings. A sandbox's is its spend and limit over its life; the one in `me` is the user's spend and limit this month, across all sandboxes including deleted ones. Both are updated about once a minute. They can't be set here: a request with a `budget` is `invalid`.
