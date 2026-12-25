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
| `GET accounts` | `{"enabled", "providers", "accounts": [Account], "restartNeeded": [name], "signIn"?: [provider]}`, only the caller's; never a secret |
| `POST accounts/test` | `{"provider", "key", "model"?}` or `{"id", "model"?}`; answers `{"result", "message"}` |
| `POST accounts` | `{"provider", "key", "label"?, "models"?, "harnesses"?}`, answers 201 with the Account |
| `PATCH accounts/{id}` | `{"label"?, "models"?, "harnesses"?}`, answers 200 with the Account |
| `PUT accounts/{id}/key` | `{"key"}`, answers 200 with the Account |
| `DELETE accounts/{id}` | 202 with `{}` |
| `POST accounts/sign-in` | `{"provider", "label"?}` for a new account or `{"provider", "account"}` for a new token of one; answers a SignIn |
| `POST accounts/sign-in/state` | `{"id"}`, answers a SignIn |
| `POST accounts/sign-in/code` | `{"id", "code"}`, answers a SignIn |
| `POST accounts/sign-in/cancel` | `{"id"}`, answers a SignIn |

`Workspace`: `{"name", "repository", "profile", "storage", "grants", "powerState", "phase", "message", "serverID", "createdAt", "repositoryMissing"?, "restartNeeded"?, "cost"?: {"spend", "budget"}}`.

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
  | `anthropic` | an API key | `claude`, `codex`, `opencode` (`claude`, `opencode`) |
  | `openai` | an API key | `claude`, `codex`, `opencode` (`codex`, `opencode`) |
  | `deepseek`, `openrouter` | an API key | `claude`, `codex`, `opencode` (`opencode`) |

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
- `restartNeeded` names running sandboxes that get the accounts, or their changes, at their next
  stop and start; a `Workspace` says it with `restartNeeded: true`. Adding or removing an
  account restarts the proxies of the caller's sandboxes once, which can break off an answer. A
  replaced key applies at once.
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

- Changes need the header `X-Kaw-CSRF` with the value from `me`, the matching cookie, and a same-origin request.
- Errors are `{"error": {"code", "message"}}` with codes `invalid`, `not_found`, `conflict`, `forbidden`, `unavailable`. Another user's sandbox is `not_found`.
- Names are each user's own: two users can have a sandbox of the same name, and nobody learns of another's ([ADR 0026](adr/0026-names-per-user.md)). A new name is a DNS label starting with a letter, at most 25 characters (fewer in a namespace of more than 20), not ending in `-proxy` or starting with `home-`. A name the caller's sandbox has is `conflict`.
- The `Workspace` object is called `<name>-<six hex digits of the owner>`; `kubectl` and `kaw` use that. The volume in the answer to `DELETE` is named after the object. Objects from before, without the digits, keep working, and so do their disks.
- A kept disk is the volume of a deleted sandbox; `name` is the sandbox's. Until it is deleted, no new sandbox can use the name. It is listed until it is gone, which can take as long as the sandbox's pod takes to stop. Volumes from before their owner was recorded, whose sandbox was already gone, are not listed: an administrator removes them.
- `DELETE disks/{name}` for a disk that is not the caller's is `not_found`; for the disk of one of the caller's sandboxes, also one still being restored, `conflict`.
- A sandbox without a `repository` starts with an empty `/workspace`: projects are added in Paseo.
- `repositoryMissing: true` in a `Workspace`: its last start could not clone the repository, and its folder is empty. It stays until the next start, also if `kaw-github-login` has cloned it since.
- `POST workspaces` without `restore` for the name of one's own kept disk is `conflict`.
- `"restore": true` makes a sandbox from the caller's kept disk of that name, with its files. `repository` and `storage` come from the disk and may be left out; another repository or a smaller size is `invalid`. Profile and grants are not remembered: send them again, among them the grant the repository's host needs. Without such a disk it is `not_found`, and `conflict` while the caller has a sandbox of that name.
- A repository that can't be cloned at the start, such as a private one, doesn't keep the sandbox from starting; `message` says so. The image's `kaw-github-login` signs in to GitHub and clones it, and each start tries again while the folder has no `.git`, without the login.
- A profile or grant can be limited to groups; using one without being in them is `forbidden`. Existing sandboxes keep what they have.
- An installation can limit each user's number of sandboxes and total storage, kept disks included. What would exceed a limit is `forbidden`, with the reason in `message`: creating, restoring and growing a volume. A restore doesn't count its disk twice. Storage of a sandbox deleted a moment ago can be missing from the count until its disk is listed.
- `cost` is there with [LiteLLM](../charts/kube-agent-workspaces/README.md#model-costs), in dollars as strings. A sandbox's is its spend and limit over its life; the one in `me` is the user's spend and limit this month, across all sandboxes including deleted ones. Both are updated about once a minute. They can't be set here: a request with a `budget` is `invalid`.
