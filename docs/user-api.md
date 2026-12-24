# User API

Served by the gateway under `/.kaw/api/v1/`, JSON only. The caller is the signed-in user; no request names an owner. See [ADR 0017](adr/0017-one-front-door-and-one-api.md).

| Request | Meaning |
| --- | --- |
| `GET me` | `{"name", "csrf", "cost"?: {"spend", "budget"}}`; also sets the CSRF cookie |
| `GET options` | `{"profiles": [{"name", "storage"}], "grants": [{"name", "hosts"}], "maxNameLength"}`, only what the caller may use; never secret names |
| `GET workspaces` | `{"workspaces": [Workspace]}`, only the caller's |
| `POST workspaces` | creates one: `{"name", "repository"?: {"url", "ref"?}, "profile"?, "storage"?, "grants"?, "restore"?}`, answers 201 with the Workspace |
| `GET workspaces/{name}` | one Workspace |
| `PATCH workspaces/{name}` | `{"powerState"?, "storage"?, "grants"?}` |
| `DELETE workspaces/{name}` | 202 with `{"volume"}`, the volume that stays |
| `GET disks` | `{"disks": [{"name", "storage", "createdAt", "repository"?: {"url", "ref"?}}]}`, the caller's kept disks |
| `DELETE disks/{name}` | 202; the disk is deleted shortly after, for good |

`Workspace`: `{"name", "repository", "profile", "storage", "grants", "powerState", "phase", "message", "serverID", "createdAt", "repositoryMissing"?, "cost"?: {"spend", "budget"}}`.

- Changes need the header `X-Kaw-CSRF` with the value from `me`, the matching cookie, and a same-origin request.
- Errors are `{"error": {"code", "message"}}` with codes `invalid`, `not_found`, `conflict`, `forbidden`, `unavailable`. Another user's sandbox is `not_found`.
- Names are each user's own: two users can have a sandbox of the same name, and nobody learns of another's ([ADR 0026](adr/0026-names-per-user.md)). A new name is a DNS label starting with a letter, at most 25 characters (fewer in a namespace of more than 20), not ending in `-proxy` or starting with `home-`. A name the caller's sandbox has is `conflict`.
- The `Workspace` object is called `<name>-<six hex digits of the owner>`; `kubectl` and `kaw` use that. The volume in the answer to `DELETE` is named after the object. Objects from before, without the digits, keep working, and so do their disks.
- A kept disk is the volume of a deleted sandbox; `name` is the sandbox's. Until it is deleted, no new sandbox can use the name. It is listed until it is gone, which can take as long as the sandbox's pod takes to stop. Volumes from before their owner was recorded, whose sandbox was already gone, are not listed: an administrator removes them.
- `DELETE disks/{name}` for a disk that is not the caller's is `not_found`; for the disk of one of the caller's sandboxes, also one still being restored, `conflict`.
- `repositoryMissing: true` in a `Workspace`: its last start could not clone the repository, and its folder is empty. It stays until the next start, also if `kaw-github-login` has cloned it since.
- `POST workspaces` without `restore` for the name of one's own kept disk is `conflict`.
- `"restore": true` makes a sandbox from the caller's kept disk of that name, with its files. `repository` and `storage` come from the disk and may be left out; another repository or a smaller size is `invalid`. Profile and grants are not remembered: send them again, among them the grant the repository's host needs. Without such a disk it is `not_found`, and `conflict` while the caller has a sandbox of that name.
- A repository that can't be cloned at the start, such as a private one, doesn't keep the sandbox from starting; `message` says so. The image's `kaw-github-login` signs in to GitHub and clones it, and each start tries again while the folder has no `.git`, without the login.
- A profile or grant can be limited to groups; using one without being in them is `forbidden`. Existing sandboxes keep what they have.
- An installation can limit each user's number of sandboxes and total storage, kept disks included. What would exceed a limit is `forbidden`, with the reason in `message`: creating, restoring and growing a volume. A restore doesn't count its disk twice. Storage of a sandbox deleted a moment ago can be missing from the count until its disk is listed.
- `cost` is there with [LiteLLM](../charts/kube-agent-workspaces/README.md#model-costs), in dollars as strings. A sandbox's is its spend and limit over its life; the one in `me` is the user's spend and limit this month, across all sandboxes including deleted ones. Both are updated about once a minute. They can't be set here: a request with a `budget` is `invalid`.
- Later: API keys.
