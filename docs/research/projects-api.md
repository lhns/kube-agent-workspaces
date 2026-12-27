# Projects over the user API

The HTTP contract of [ADR 0041](../adr/0041-projects-are-a-job-of-the-platform.md), for whoever builds a client. The rest of the API, its errors and the CSRF header are in [user-api.md](../user-api.md). All paths are below `/.kaw/api/v1/`.

A project is asked for once. The request is kept with the sandbox, so the browser may be closed: the sandbox makes the project when it runs, and adds it to Paseo and, where its image has it, to the second interface's server.

## Requests

| Request | Meaning |
| --- | --- |
| `POST workspaces` | as before, with one more field `"project"?: NewProject`. Creates the sandbox and asks for the project in one step, or does neither. 201 with the Workspace |
| `GET workspaces`, `GET workspaces/{name}` | each Workspace has `"projects": [Asked]`: what was asked for, without its state |
| `GET workspaces/{name}/projects` | `{"projects": [Project], "answered", "problem"?}`: what was asked for, with its state. This one asks the sandbox, for at most 5 s |
| `POST workspaces/{name}/projects` | `NewProject` with `"gitServers"?`, `"gitAccounts"?` and `"powerState"?: "On"`, which mean the same as in `PATCH workspaces/{name}` and are written in the same step. 201 with the Project |
| `POST workspaces/{name}/projects/{id}/retry` | `{"kind"?: "existing", "gitServers"?, "gitAccounts"?}`; `{}` tries the same again, `"existing"` takes the folder that is there. 200 with the Project |
| `DELETE workspaces/{name}/projects/{id}` | takes it off the list, 200 with `{}`. It deletes no folder and no project; a copy that is still running is stopped |

`NewProject`: `{"kind", "name"?, "url"?, "branch"?}`

| `kind` | `name` | `url`, `branch` |
| --- | --- | --- |
| `folder` | required; the folder's name is made of it | not allowed |
| `clone` | the repository's name if left out | `url` required, https only; `branch` optional |
| `existing` | required: the name of the folder directly below `/workspace` | not allowed |

The server of a `url` is opened for the sandbox by itself, unless profile or grants reach it: whoever asks for a copy has typed its address. A private repository also needs its account in `gitAccounts`. `gitServers` and `gitAccounts` are whole lists, as in `PATCH`: send what the sandbox has, and the new one.

`Asked`: `{"id", "kind", "name", "folder", "path", "url"?, "branch"?, "createdAt"}`. `path` is `/workspace/<folder>`. A client finds the finished project in its own server by this path: there is no ID that all servers share.

`Project` is `Asked` with `"state"`, and where they apply `"noBranch": true` and `"failure": {"code", "message", "text"?}`.

## States

| `state` | Meaning |
| --- | --- |
| `waiting` | not begun, as far as is known: the sandbox is starting, off or busy with another project |
| `working` | being made, copied or added |
| `done` | it is in every server that runs in the sandbox. With `noBranch` the branch wasn't there, and it is on the repository's default one |
| `failed` | see `failure`; it stays so until a retry |

- `answered` is false when the sandbox didn't answer, for example because it is off or still starting. Every state is then `waiting`, which says nothing about a project that was finished before. Show the sandbox's own state in that case.
- `problem` says why waiting doesn't help: `restart` (the sandbox runs since before this feature: stop and start it once) or `image` (its image can't do it). It is there only while something is asked for.
- Ask every 2 to 3 seconds while something is `waiting` or `working` in a sandbox that is `Starting` or `Running`, and not at all without `projects`.
- **A `done` one stays on the list until it is taken off.** `DELETE` it once your server lists the project. The next `POST` to this sandbox also takes off all that are done.
- A sandbox does one project at a time, in the order asked.

## Failures

`message` is a plain sentence of the gateway's to show. `code` is for the button beside it. `text` is what git or a server said, only with `other`: it comes **from the sandbox and is untrusted**, at most 300 characters, without control characters. Show it as text only, never as markup or a link.

| `code` | `message` | What helps |
| --- | --- | --- |
| `signin` | The code couldn't be copied. If the repository is private, SANDBOX needs an account on HOST. | retry with `gitAccounts` |
| `blocked` | SANDBOX may not connect to HOST yet. | retry: it opens HOST again |
| `unreachable` | HOST can't be reached. | retry; `POST git/check` says whether it is private |
| `notfound` | There is no repository at this address, or your account may not see it. | |
| `exists` | SANDBOX already has a folder named FOLDER, maybe from a project you removed. | retry with `"kind": "existing"` |
| `timeout` | Copying took longer than 5 minutes and was stopped. | retry |
| `other` | The project couldn't be created. | retry; `text` |

After a change of servers or accounts the sandbox's new proxy may take up to two minutes. The sandbox tries again in that time and stays `working`; a failure comes only after it.

## Refused requests

`{"error": {"code", "message", "field"?}}`; the messages can be shown as they are. `field` is `name`, `url` or `branch` where one is at fault. Nothing was changed. Other errors are those of `POST` and `PATCH workspaces`.

| Status, `code` | `message` |
| --- | --- |
| 400 `invalid`, `url` | Use the address you clone from, starting with https:// |
| 400 `invalid`, `branch` | This isn't a branch name. |
| 400 `invalid`, `name` | Give the project a name. |
| 400 `invalid`, `name` | Use a name of at most 100 characters. |
| 400 `invalid`, `name` | Use a name without line breaks or other control characters. |
| 400 `invalid`, `name` (`existing`) | Use a name without / or \ that doesn't start with a dot. |
| 400 `invalid` | another `kind`, or a field the kind doesn't take |
| 409 `conflict`, `name` | SANDBOX already has a project named NAME. Choose another name or another sandbox. (`clone`: only "Choose another sandbox.") |
| 409 `conflict` | SANDBOX already has 20 projects waiting: take one off the list first. |
| 409 `conflict` | This project hasn't failed. (retry of one that waits, works or is done) |
| 503 `unavailable` | Projects can't be set up yet: the administrator has to update the platform's CRDs. (nothing was created) |
| 404 `not_found` | no such sandbox, or no such project |

The server knows the projects asked for here, not those made in an interface. A client that has its server's list should check a name against it first; otherwise the project fails with `exists`. An ssh address such as `git@HOST:PATH` is refused: turn it into the https one before sending, as Paseo's plugin does.

## Example

```
POST workspaces
{"name": "shop", "gitAccounts": ["a1b2c3d4e5f6"], "project": {"kind": "clone", "url": "https://codeberg.org/me/shop.git", "branch": "dev"}}

201 {"name": "shop", "phase": "Starting", …, "gitServers": ["codeberg.org"],
     "projects": [{"id": "p0f1e2d3c4b5a", "kind": "clone", "name": "shop", "folder": "shop", "path": "/workspace/shop",
                   "url": "https://codeberg.org/me/shop.git", "branch": "dev", "createdAt": "2026-12-27T19:00:00Z"}]}

GET workspaces/shop/projects
200 {"answered": true, "projects": [{"id": "p0f1e2d3c4b5a", …, "state": "failed",
     "failure": {"code": "signin", "message": "The code couldn't be copied. If the repository is private, shop needs an account on codeberg.org."}}]}
```
