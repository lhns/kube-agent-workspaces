# Design: Git servers and Git accounts

For lines A5 and A6 of `docs/spec.md`, with X2. Base: main at 9c36fbb plus the branches `account-sign-in` (ADR 0032) and `projects-apart` (ADR 0034), which must be merged first.

"Tried" means tried on 25 December in containers with made-up tokens: iron-proxy 0.65.0, gh 2.108.0, git 2.47, a real Forgejo 13.0.5, public repositories read without a login, and a stand-in for GitHub. "Read" means read in source, "docs" in the vendor's documentation. **Nothing was tried with a real GitHub account, on the cluster, with network policies or in the real workspace image.**

## 0. After the trial with a real GitHub account (25 Dec; counts over everything below)

- `gh auth login --web --no-expiring` (gh of the workspace image) gave a `gho_` token without an expiry: GitHub sends no expiry header, and gh stored no refresh token. Scopes: gist, read:org, repo. Listing and searching repositories answered 200.
- **So renewing isn't built.** If a sign-in ever yields an expiring token, it is refused with a plain message that points to pasting a token, and a token GitHub no longer accepts shows `Sign in again`. Everything below about renewal, refresh tokens and their storage goes, also from the ADR; one line there says why and what would bring it back.

## 1. In short

1. **Any public Git server works by typing an address.** The user's click opens that server for that one sandbox, for reading. Nobody lists it first, and an agent can't open one.
2. A user has any number of Git accounts, on GitHub and on any other server. Each is an `Account` with a kind and an address, and its token in a Secret.
3. **A sandbox has the accounts chosen for it, at most one per server, none by default.** Its proxy adds the token. The sandbox holds only stand-ins. With an account, pushing works too.
4. In New project, the address decides which server is opened, and a search result which account is given. For an existing sandbox the dialog says what changes. Later both are changed under `Access`.
5. Changing either replaces the sandbox's proxy, not the sandbox.
6. **GitHub: a button and a code, from the first release.** The sign-in service runs the unchanged `gh`, which also renews the sign-in if GitHub makes it expire (tried with a stand-in for GitHub). No app of our own, nothing to set up at GitHub. A pasted token is the second way, and the way for other servers.
7. Only servers on private networks, or with a CA of their own, need the administrator: `accounts.gitServers` (section 6).
8. Search goes through the gateway and the controller, over all accounts of the user. No sandbox is needed.
9. The sign-in inside a sandbox goes, and logins left there are removed.

LiteLLM has no part in this. It is still switched on wherever accounts are, because `accounts.enabled` needs it today. Undoing that is not part of A5 and A6. Opening a server without an account doesn't depend on `accounts.enabled`.

## 2. Whose choice: sandbox or project

**The sandbox is the honest boundary.** All its projects run as the same user behind the same proxy. The proxy sees a host and a path, not which project asks. The stand-in is no secret: any agent in the sandbox can send it (tried with plain curl). A choice per project inside one sandbox could only set defaults, which an agent in the project next door can ignore. It would look like a limit and be none, so it isn't offered.

A real choice per project is a sandbox of its own for that project. The dialog makes that the short way: `New sandbox`, account included.

The proxy could limit an account to some repositories by path (tried: `/ann/pub/*` let push and clone of that repository through and nothing else). But that also applies to the whole sandbox, and shuts out the API, so gh and pull requests. A token limited at the server does it better.

**One account per server in a sandbox.** git and gh ask per host, and gh knows one `GH_TOKEN`. Two would need a rule by repository, and agents would mix them up. Who needs both for one server uses two sandboxes.

## 3. What the trials showed

### Forgejo (real server, port 3443, own CA, private address)

| Question | Result |
| --- | --- |
| Clone, push, deleting a branch, private repository | Work with the same `replace` rule as GitHub. git sends `Basic base64(git:placeholder_git)`. Any user name works with a token. |
| **git LFS** | **Gives the token away.** Forgejo's answer to an LFS request repeats the login it was sent, in Basic, and by then that is the real token. So the token must not go to LFS paths. |
| Token only for `/api/v1/*`, `/*/*/info/refs`, `/*/*/git-upload-pack`, `/*/*/git-receive-pack` | Clone, push, API and search work. Six spellings of the LFS path got no token; paths with `..` are refused by the proxy with 400. |
| git-lfs, if someone installs it | With the server's other paths open it repeats its 401 without end (5000 requests in three minutes). With only the paths above open it gets 403 and stops at once. |
| API with `token` or `Bearer` and the stand-in | Works: `/user`, search, creating a pull request. |
| Two servers in one proxy, same stand-in, two tokens | Each server gets only its own token. One stand-in is enough. |
| Token permissions | `repository: read and write` and `user: read` are enough for clone, push, search, check and pull requests. Without `user` the check says 403; without `repository` the search says 403. The stand-in can't make new tokens, keys or apps with them (403: needs `user: write`), but `/api/v1/users/LOGIN/tokens` lists the names and last characters of the user's tokens. So only `/api/v1/repos/*` and `/api/v1/user` are opened (tried on Codeberg: other API paths get 403 from the proxy). Comments on pull requests also need `issue: read and write`. |
| Token for reading only | Clone works, push fails with `Forbidden`, 403. Not visible when the token is added. |
| Token with "public only" | `/user` works and private repositories say 403. |
| Wrong token | API 401; git `Authentication failed for`. Public repositories still clone. |
| Search | `/repos/search?q=` finds private ones, also by `owner/name`, and those shared by others. With an empty `q` it also lists others' public ones; `/user/repos` lists only the user's own and those shared with them, not sorted by date. |
| Commit address | `/user` gives the real address **even if the user hides it**. `/users/LOGIN` **without** the token gives the `noreply` one. |
| Private address | With today's refused ranges: 502, `denied by upstream_deny_cidr`. With this one address taken out, as `without` does for LiteLLM: works. |
| Private CA | Without it: 502. With `SSL_CERT_DIR=/etc/ssl/certs:<folder>`: works, also with the links Kubernetes makes in a mounted folder, and public servers still work. |
| Port | A plain entry in the allow list opens every port of the host. A rule with `ports` refuses the others with 403. The token's rule takes `ports` too. |
| Commit name per server | `includeIf "hasconfig:remote.*.url:…"` in a file that `/etc/gitconfig` includes: right name per server, also in worktrees; the user's own global setting wins; a missing file is no error. Also with git 2.39.5 of our base image as user 1000. |
| `gh` with only a Forgejo account | See section 7. |

### Any public server, and names that lead inside

| Question | Result |
| --- | --- |
| Clone without a login through a rule for git's reading paths only, at any depth | Clone and fetch work: Codeberg, a public Forgejo; gitlab.com with nested groups; git.kernel.org five folders deep. |
| Push, API, web pages, another port there | Refused by the proxy, 403. |
| A name that leads to a private, loopback or metadata address, one that has several such addresses, an IPv4 address written as IPv6 | 502, `denied by upstream_deny_cidrs`. The proxy checks the address it connects to, not the name. |
| A name whose answer changes from public to private | Same: each connection is checked anew. |
| `0.0.0.0`, and private addresses behind NAT64 (`64:ff9b::/96`) | **Not in `denyCIDRs` today:** the proxy tried to connect. `0.0.0.0` means the proxy's own pod. Both have to be added. |
| Redirect to another server | The proxy doesn't follow (read, and tried with the stand-in); git does, and its new host isn't open. |
| Our own client in Go with the same check (`lab/guard`, with tests) | Refuses 13 spellings of inside addresses, other ports, and an unlisted port of a listed address; doesn't follow a redirect. |
| User name and token both replaced | Works with two rules on one header. Needed for servers that check the user name. |
| Forgejo sign-in with a code | Not there: 404, and its description lists only `authorization_code` and `refresh_token`. |

### GitHub's sign-in with expiring tokens (unchanged gh, stand-in)

| Question | Result |
| --- | --- |
| Sign in without `--no-expiring` | gh keeps token, refresh token and both dates in `hosts.yml`. |
| That file in a new, empty home; `gh auth token` | Prints the token. If it ends within 10 minutes, or ended days ago, gh renews it first and rewrites the file. |
| The same old file twice | The second time GitHub refuses the refresh token; gh removes it from the file and exits with 1. |
| GitHub not reachable | gh prints the **old** token and exits with **0**; the file is unchanged. So the file tells whether it worked, not the exit code. |

### GitHub (stand-in)

| Question | Result |
| --- | --- |
| git and `gh repo list`, `gh search repos` with Paseo's arguments, `gh api`, `gh pr create` | Work with one `replace` rule: the proxy decodes Basic, replaces and encodes again. |
| 60 MB push and clone | Work, no slower than without the proxy (20 MB compared). |
| LFS, redirects, another allowed host | The real token never reached another host. Whether GitHub's own LFS answer repeats the token can't be told from a stand-in: the rule below leaves LFS out there too. |
| New token in the mounted file | Used after at most the `ttl`, without a restart, also with the link swap Kubernetes does. |
| **File removed** | **The proxy keeps the old token until it restarts.** Taking an account away must replace the proxy. |
| Line break at the end of the token | Every request fails. The intake refuses it already. |
| `inject` instead of `replace` | Works, but overwrites every Authorization header to the host. Not used. |

## 4. Signing in to GitHub, and staying signed in

**The unchanged `gh` in the sign-in service, for signing in and for renewing.**

| Question | Answer |
| --- | --- |
| Can a token made by `gh` be renewed? | Yes, by gh itself. `gh auth token` does it (tried with the stand-in, and written for GitHub: read). **Whether real GitHub gives and renews such tokens as documented is step 0 of section 13.** |
| Does it need a client secret? | GitHub says not for tokens from the code sign-in ([docs](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/refreshing-user-access-tokens)). gh sends its own all the same, which is in its public source (read). |
| Does our code use gh's client ID or secret? | No. We keep gh's file and run gh. That is the user's gh on our server, as `claude setup-token` in ADR 0032. |
| Does that force an app of our own? | No, if step 0 holds. If not: the administrator's GitHub App, below |
| What must the administrator do? | Set `accounts.signIn.image`, as for Claude. Nothing at GitHub. Without it, pasting a token works. |
| Whose app does the user see? | "GitHub CLI". Our dialog says so. I found no rule of GitHub for or against this use. |

It isn't held up by organisations' app restrictions, as GitHub CLI is a [privileged app](https://docs.github.com/en/apps/oauth-apps/using-oauth-apps/privileged-oauth-apps); SAML may ask for its own approval. It reaches everything the user can: `repo`, `read:org`, `gist`. GitHub keeps at most ten tokens per user, app and scopes: a new one then ends one not used for long, also one of the user's own computers.

**We ask for a token that doesn't expire, and handle both.** gh 2.108 asks for expiring ones by default; with `--no-expiring` it asks for the other. GitHub decides. A lasting token never has the gap below, so it is worth asking for. If GitHub gives an expiring one, the same code path renews it, and nobody notices a difference in the dialog.

### Renewing

A GitHub token then lives 8 hours, its refresh token 6 months, and **using the refresh token ends both old ones at once** (docs).

| Step | Who |
| --- | --- |
| 1. 8 minutes before the end, whether a sandbox runs or not. gh renews only in the last 10 minutes | the controller, in the account's reconciler, one at a time per account |
| 2. `POST /v1/refresh` with gh's file | controller to sign-in service |
| 3. New home in memory, file in, `gh auth token`, file out, home deleted | the service |
| 4. It keeps the answer for 15 minutes under the hash of the old file, in memory. If the answer got lost, the controller asks again and gets the same one instead of spending the token twice | the service |
| 5. New token and new file in one write to the Secret, **before anything uses them** | the controller |
| 6. An annotation on the user's proxy pods that mount this Secret, so that Kubernetes hands the new file on at once instead of within a minute. Needs the right to patch pods | the controller |

- File unchanged: GitHub wasn't reachable. Again after a minute, without end; it also works after the token's end.
- File without a refresh token: the sign-in is over. The account gets `Ready: False`, reason `SignInNeeded`, and the page says `Sign in again`. The sandboxes keep their choice, and work again once that is done.
- **What can still end it:** the service dies between GitHub's answer and step 5; the platform is off for 6 months; the user or GitHub ends it. Each time the answer is `Sign in again`.
- **The gap:** from GitHub's answer until the proxies have the new file, requests get 401. By the parts it should be a few seconds every 8 hours: the write, Kubernetes, and the proxy's `ttl`, set to `1s`. **Not measured.** What runs already isn't cut. If it hurts, iron-proxy has a hook that asks a service after a 401 and repeats the request (read). It would need a way from every proxy to a service with tokens, so it isn't built now.

### The other ways

| | Why not now |
| --- | --- |
| GitHub App of the administrator's own | They register an app, switch on the code sign-in and put its client ID in the chart, and each organisation installs it. It gives chosen repositories and our own name on GitHub's page. It is also the way out if GitHub ever stops gh's use here. Tokens always expire, so the renewing above is needed either way |
| OAuth app of our own | each organisation approves it; no gain over gh |
| Pasted token | is there, as the second way: fine-grained tokens limit it to chosen repositories. It ends on the date the user chose |
| A button for Forgejo | It has no sign-in with a code (tried). Its built-in apps only send the browser back to `127.0.0.1` on the user's computer (docs), so the user would have to copy an address from an error page. An own app must be registered on the server first. Both are more work than a token |

## 5. Data

`Workspace.spec`:

- `gitAccounts`: account IDs, at most 8, one per server.
- `gitServers`: hosts opened for reading, at most 20, such as `codeberg.org`; a listed private one with its port. The server of a chosen account needn't be in it.

Both are lists like `grants`: written whole, and not remembered for a kept disk; restoring asks again.

`Account` (`api/v1alpha1/account_types.go`), as it assumes models today:

- `provider` gets `github`, `forgejo` and `git`. This is the **kind**: it says how to check, search and name.

| Kind | Which | Can |
| --- | --- | --- |
| `github` | github.com | everything |
| `forgejo` | recognised by `GET /api/v1/version`; Gitea too (untested) | everything, by token |
| `git` | any other, GitLab too | clone and push with user name and token; no search, no check before the first use, no name for commits |

- New `server`: the **address**, `https://HOST[:PORT]`. Required for Git accounts, empty for others, unchangeable.
- `label`: the login name, set by the intake; for `git` the user name typed.
- New `commit: {name, email}`, set by the intake, empty for `git`.
- `models` optional and `harnesses` empty for Git accounts, by a rule on the spec.
- `status`: `Ready` at once, no cost. New `status.renewAt` for expiring sign-ins.
- Secret `account-<id>`: `key` is the token; new `session`, gh's file; new `username` for `git`. Only `key` and `username` are ever mounted in a proxy.

The same login on the same server twice is refused: `conflict`, `you have this account already`. Git accounts count towards `MaxPerUser`.

`internal/accounts`: Git kinds are **not** in `Providers`, which are vendors of models. New `Git(provider) bool` and `CheckGitToken(provider, token)`:

- `github`: `^(gho_|ghp_|github_pat_)[A-Za-z0-9_]+$`, `that is not a GitHub token: it starts with github_pat_ or ghp_`.
- others: `^[\x21-\x7e]{8,512}$`, `that is not an access token`.

Places that take every account for one of a model:

| Place | Change |
| --- | --- |
| `checkAccount` | Git: label, server and commit; no models, no harnesses |
| `offered`, `syncAccountKeys`, `sweepAccounts` | nothing: they skip accounts without harnesses. Add a test |
| `AccountReconciler.Reconcile` | Git: before and without LiteLLM: renew if due, set `Ready`, come back at `renewAt` |
| intake `create`, `replaceKey` | branch for Git; `test` refuses it |
| gateway `listAccounts` | Git accounts in a field of their own, so the model picker needs no change |
| gateway `patchAccount` | refuses Git accounts: `invalid` |

## 6. Servers

### Opening one

Only `POST workspaces` and `PATCH workspaces/{name}` do it, on the user's click. **An agent can't** (read):

- A sandbox's network policy lets it reach its own proxy and nothing else: not the gateway, not the home server, not the controller.
- Through the proxy it could only reach the gateway by its public name. The gateway refuses to open its own `publicHost`. It also believes only the sign-in proxy's address, and every change needs a cookie, a matching header and the same origin.
- The home server has no right to the API; the browser makes the request.
- The host comes from what the user typed, never from what a sandbox reports, such as a project's remote. Where our page offers to open one, it shows the host on the button.
- This rests on X1: something from a sandbox that ran in the user's browser could do all the user can, this too.

**Accepted as an address:** `https://HOST/PATH`, port 443. Refused with a text: an IP address, a name without a dot, names ending in `.local`, `.internal`, `.svc` or the cluster's domain, `publicHost`, user names in the address, `ssh://` and `git@` (`Use the address that starts with https://`), another port unless listed. This is only for good texts. The guard is below.

**What is open on it:**

| | Paths |
| --- | --- |
| without an account | `…/info/refs`, `…/git-upload-pack`: clone and fetch |
| with a `git` account | also `…/git-receive-pack`: push |
| with a `forgejo` account | also `/api/v1/repos/*` and `/api/v1/user`: search, pull requests, comments. Not the user's own tokens and keys |

`…` is one to eight folders, written out, as the proxy's `*` stands for one (tried). Pushing without an account would need a login inside the sandbox; choosing an account is the way. Nothing else works there: no web pages, no LFS, no servers with git's old "dumb" protocol, no submodules from a second server until it is opened too. A host that `allowedHosts` or a grant opens already is dropped from the list, so nothing is replaced for it.

**It goes away** under `Access`, or with the sandbox. Not by itself when the last project from there is removed: the controller doesn't know the projects.

**It replaces the proxy**, as a changed grant does today.

### Private networks stay closed

Three guards, each enough by itself for the usual case:

1. The proxies' network policy: public addresses on 443 only.
2. `upstream_deny_cidrs` in the proxy, checked on the address it connects to, for every connection (tried, also with changing answers). **Add `0.0.0.0/8` and `64:ff9b::/96` to `denyCIDRs`.** All guards take for granted that the cluster's pods and Services have addresses in the private ranges; a cluster with others would have to list them. To be checked on this one.
3. The controller's own requests, to check a token, search or look at an address, use one HTTP client (`lab/guard/guard.go`): the same list checked on the address as it is dialled, port 443, no redirects, no proxy from the environment, 10 s, at most 2 MiB. The chart doesn't limit the controller's network, so this client is the only guard there. Nothing in the controller may call a typed address in another way.

The gateway and the home server call no typed address. The sign-in service only runs gh, for github.com.

### Servers on private networks

```yaml
accounts:
  # Git servers on a private network, or with a CA of their own (ADR 0035). Public ones need no
  # entry. This lists what users may open, it opens nothing by itself.
  gitServers: []
  #   - url: https://git.example.org       # https, host and optional port, no path
  #     # Where the name leads if that is a private address, or if the port isn't 443: exactly
  #     # these addresses are allowed, on that port only.
  #     addresses: [192.168.1.20]
  #     # If the certificate isn't from a public CA: the CA in PEM.
  #     ca: |
  #       -----BEGIN CERTIFICATE-----
```

The chart refuses anything else than `https://HOST[:PORT]`, `github.com`, a server listed twice, and `addresses` that aren't single IP addresses.

| What it does | Where |
| --- | --- |
| takes `addresses` out of the refused ranges | only in proxies whose sandbox has this server open, with `without`; and in the controller's client |
| opens `addresses` on that port | the chart's NetworkPolicy `proxy-egress`, for all proxies; the line above keeps it shut in the others |
| `ca` | one more file in the same proxies' ConfigMap, in a folder of its own; `SSL_CERT_DIR=/etc/ssl/certs:/git-ca` on `tls`. Such a proxy trusts this CA for every host. The sandbox needs nothing |

**A public name can lead to a private address inside the cluster**, if the network's own DNS answers differently. Then the server counts as private and needs an entry. The page says so when the address is typed:

`HOST leads to a private address here, and sandboxes may not connect to those. If this is your own server, the administrator can allow it: accounts.gitServers in the chart.`

**A server in the same cluster.** If the name leads to a Service or an ingress, a policy by address may not match, since many clusters check the pod's address after translation. Then the administrator adds a policy of their own, as policies add up:

```yaml
spec:
  podSelector: {matchLabels: {workspaces.lhns.github.io/role: proxy}}
  policyTypes: [Egress]
  egress:
    - to: [{namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: forgejo}}}]
      ports: [{protocol: TCP, port: 3000}]   # the pod's port
```

It goes in the README. TLS is needed inside too: the proxy sends the token over nothing else.

### The risk that remains

An agent can send what it knows to a server the user opened: hidden in the addresses it reads there, or by pushing if the sandbox has an account on it. So open only servers whose operator you trust, and choose an account only for sandboxes whose agents may do everything it can.

What an account can do: read every repository it reaches and push it elsewhere on that server, overwrite and delete branches, make a repository public, add collaborators and deploy keys. The last two outlive the removal of the account. New against today: agents can't read or keep the token, and the user sees which sandboxes have it. GitHub's sign-in doesn't ask for `delete_repo` and `workflow`. For less: a fine-grained token.

## 7. Proxy and sandbox

`render.Workspace` gets `Git Git`, independent of `LLM`:

```go
// Git is what a workspace uses of Git servers (ADR 0035).
type Git struct {
	Accounts []GitAccount       // the chosen ones, at most one per server
	Hosts    []string           // opened for reading, without those of Accounts
	Listed   []config.GitServer // of the two above, those on private networks
	StandIns bool               // accounts are on
}
```

The reconciler fills it in a new `addGit`: IDs from `spec.gitAccounts` that exist, belong to the owner, are valid, aren't being deleted and have their Secret; the first per server. A host on another port than 443 counts only while it is listed. Whatever doesn't hold is left out silently: a removed account must not stop a sandbox.

`AllowsRepository` goes from the gateway's and the controller's check of `spec.repository`: whoever creates a sandbox with a repository through the API has typed its address, so the gateway adds its host to `gitServers`. Old sandboxes keep working, as their hosts are in `allowedHosts` or a grant.

**Proxy, one allowlist rule per server and one entry of `secrets` per account:**

```yaml
allowlist:
  rules:
    - {host: git.example.org, ports: [443], methods: [CONNECT]}   # the tunnel has no path
    - {host: git.example.org, ports: [443], methods: [GET, HEAD, POST, PUT, PATCH, DELETE], paths: [...]}   # section 6
secrets:
  - source: {type: file, path: /git/<id>/key, ttl: 1s, failure_ttl: 1s}
    replace: {proxy_value: placeholder_git, match_headers: [Authorization]}
    rules:
      - {host: git.example.org, ports: [443], require_tls: true, paths: [...]}   # the same paths
```

- Without an account only `GET` and `POST` are open.
- **The paths are what keeps X2.** LFS answers repeat the token (section 3), so nothing under `info/lfs` may get it. For GitHub: the three git paths on github.com, everything on api.github.com. **LFS on private repositories therefore doesn't work.** Nothing is lost today: the image has no git-lfs, and clones have the small pointer files. Later it needs a proxy that also cleans answers. A **grant** that replaces a token for a Forgejo or Gitea host has the same hole today, if it sends Basic logins; the README should say so.
- Kind `git`: a second entry replaces `placeholder_user` with `/git/<id>/username` (tried).
- The `tls` container mounts each chosen Secret as a folder with `key`, for `git` also `username`, never `session`. Not `subPath`, which Kubernetes doesn't update. `sni` gets nothing.
- `ConfigHash` gets the accounts' IDs and the CA, not the tokens.
- GitHub's hosts are in `allowedHosts` already. `codeload`, `raw` and `release-assets` don't get the token: GitHub redirects to signed addresses there (from its known behaviour, not tried).
- `placeholder_git` and `placeholder_user` can't meet another stand-in: grants have `placeholder-<name>`, accounts `placeholder_account_<id>`.

**What a change needs**

| Change | Effect |
| --- | --- |
| Server opened or closed; account chosen, changed or taken away | the sandbox's proxy is replaced; the sandbox keeps running. Connections through the old proxy end, so a running agent may have to repeat a request, as with a changed grant today |
| New token for the same account, or renewed by us | nothing is replaced; used within seconds to two minutes (section 4; not measured) |
| Account removed | the proxies of the sandboxes that had it are replaced: a proxy keeps a removed token until it restarts (tried) |
| Sandbox running since before this release | must be restarted once to use an account, as the parts below are missing. Reading from an opened server works without |

**Sandbox, whenever accounts are on, whatever is chosen.** Always the same, so that a choice needs no restart:

- `GH_TOKEN=placeholder_git` and `KAW_GIT_ACCOUNTS=1` in the session and in the `clone` init container.
- **The login for git is fixed in the image.** github.com: `gh auth git-credential`, as today. Everything else: a small `kaw-git-credential` in `/etc/gitconfig`, which answers any `https` host but github.com with `placeholder_user` and `placeholder_git`, and says nothing without `KAW_GIT_ACCOUNTS` (tried: `lab/kaw-git-credential`). It doesn't know the servers, so a newly opened one works at once. Where the user name doesn't matter, the server ignores it.
- git asks for a login only when a server demands one. Then, without an account, it says `Authentication failed for`.
- A user's own login for a server goes before ours with an empty `helper =` line first, as gh writes it (tried).
- **The commit name of chosen accounts:** a ConfigMap `NAME-git`, mounted at `/etc/kaw/git`, included by `/etc/gitconfig`:

```ini
[includeIf "hasconfig:remote.*.url:https://git.example.org/**"]
	path = git.example.org   # [user] name, email
```

- It follows a change within a minute or two. If gVisor doesn't pass on changes of a mounted ConfigMap (to be tried), at the next start; nothing else depends on it.
- `commit.name` can hold anything the user typed on the server: refuse control characters, escape `\` and `"`.
- A repository without a remote on such a server keeps "Sandbox agent". **The user's own setup (U1) and `git config --global` win.**

**A grant that sets `GH_TOKEN` or `GITHUB_TOKEN`** and a GitHub account exclude each other: the gateway refuses both together, `the access "NAME" already brings a GitHub token`, and the controller leaves the account and `GH_TOKEN`'s stand-in out.

**Side effect of the constant stand-in:** in a sandbox without a GitHub account, `gh` says `HTTP 401: Bad credentials`, and a tool that sends `GH_TOKEN` to GitHub by itself gets 401 where it was anonymous before. mise isn't one (tried). Setting the variable only once an account is chosen would avoid it, at the price of a restart for every first choice. If such a tool turns up, a wrapper that sets it only for `gh` is the way out (tried).

**`gh` with only a Forgejo account** (tried): in a Forgejo repository `gh pr list` and `gh repo view` say `none of the git remotes configured for this repository point to a known GitHub host … please use gh auth login`. Clear, but the advice is wrong. The agents' notes say what to do instead.

**No command for Forgejo.** git covers clone and push, and pull requests work with curl and the stand-in (tried). Paseo's pull request panel for Forgejo runs `tea` with a login of its own (read), so it stays empty for these projects. Adding `tea` for it is a feature of its own.

**Image**

- `/etc/gitconfig` gets `kaw-git-credential` and `include.path=/etc/kaw/git/config`.
- `kaw-github-login` goes.
- The entrypoint removes an old login, in the background, only if `GH_TOKEN` is `placeholder_git`: `env -u GH_TOKEN gh auth logout --hostname github.com`, and if that fails the same with `--no-revoke`; with several logins once per `--user`. The first also revokes that login's token at GitHub (tried against the stand-in). Logins to other hosts stay.
- With it goes the global `user.name` and `user.email`, if the address is that login's `…+LOGIN@users.noreply.github.com`: our script wrote it, and it would win over every chosen account.
- `agent-notes.md`, if `KAW_GIT_ACCOUNTS` is set: `Git: the user opens servers and chooses accounts for this sandbox; the proxy adds the token. GH_TOKEN and the login git gets are stand-ins. "Bad credentials", "Authentication failed" or a refused host (403): don't log in; ask the user to open the server or choose an account for this sandbox under Access. gh is for GitHub only. On a Forgejo server use its API with curl and "Authorization: token placeholder_git".`

Where accounts are off, `gh auth login` in a terminal still works.

## 8. Sign-in service

`image/account-sign-in.js` gets a second way to run a command. Keep one `SignIn` class; what differs goes into a table by provider.

| | Claude, as built | GitHub |
| --- | --- | --- |
| Command | in `script`, a terminal | without a terminal, input closed: `gh auth login --hostname github.com --git-protocol https --web --no-expiring` |
| Environment | as built | also `GH_TELEMETRY=false`, `GH_NO_UPDATE_NOTIFIER=1`, `GH_PROMPT_DISABLED=1` |
| Shown | link | the fixed link `https://github.com/login/device` and `userCode`, from the line `one-time code: XXXX-XXXX` on stderr, `^[A-Z0-9]{4}-[A-Z0-9]{4}$` |
| From the user | a code | nothing: `code` is refused |
| Result | the token, found in the output | after exit code 0: `gh auth token --hostname github.com` with the same HOME, and the file `hosts.yml` |

- As built, the service ignores stderr and deletes HOME when the command closes. gh prints the code on stderr, and the second command needs that HOME.
- New field of the state: `userCode`, only while `waiting`. `SignInState` in Go gets it too.
- `SignInProviders` gets `github`. For it `label` may be missing in `SignInRequest`. The intake gets the file as `session`.
- Exit code other than 0: `Signing in didn't work. Try again.`
- New `POST /v1/refresh` `{provider: "github", session}` → `{key, session}`, `{ended: true}` or 503. As section 4: the answer is by the file, not the exit code. Same shared token as the rest; the NetworkPolicy lets the controller in. The file stays opaque to the service; the controller reads the two dates in it.

Several GitHub accounts: GitHub signs in whoever the browser is signed in as. For a new account whose login is there already, the intake's `conflict` is shown with `Switch to the other account on GitHub first.` "Sign in again" and "New token" with another login are refused by `replaceKey`: `this is LOGIN, not OLD`. The account in the sandboxes must not change unseen.

## 9. API

### Gateway

| Request | Answer |
| --- | --- |
| `GET accounts` | new `git: {"signIn": bool, "accounts": [{"id", "kind", "server", "login", "pasted", "signInNeeded", "createdAt"}]}` |
| `POST accounts` `{"provider": "github", "key"}` or `{"provider": "git", "server", "key", "username"?}` | 201. The controller finds out whether it is `forgejo`. If it isn't and `username` is missing: `invalid`, field `username`. `label`, `models`, `harnesses` are `invalid` |
| `PUT accounts/{id}/key`, `DELETE accounts/{id}` | as today |
| `POST accounts/sign-in` `{"provider": "github"}`, or with `account` | as for Claude, without `label` |
| `GET accounts/git/repositories?query=…` | below |
| `POST git/check` `{"url"}` | `{"host", "state"}`, below |
| `POST workspaces`, `PATCH workspaces/{name}` with `gitServers: [host]`, `gitAccounts: [id]` | as `grants`: whole lists. Accounts: the user's own, Git, one per server, no such grant. `conflict` for two on one server. Servers: section 6 |
| `GET workspaces` | both lists, accounts without removed ones |

**`git/check`** looks up the name and asks for `URL/info/refs?service=git-upload-pack` without a login. It is for texts only; the guards of section 6 decide.

| `state` | When |
| --- | --- |
| `open` | 200 and git's content type |
| `login` | 401, 403 or 404: private, or not there; servers don't say which |
| `private` | the name leads to a private address and isn't listed |
| `moved` | redirect to another host, with `to`: the new host. `This address leads to NEW. Use that one.` |
| `unreachable` | no answer, or anything else |

30 a minute per user. It says nothing more, so that it can't be used to look around. The intake exists only with `accounts.enabled`; without it the dialog leaves the check out, and the failure texts say what went wrong.

**Search** answers `{"repositories": [{"id", "account", "nameWithOwner", "description", "visibility", "updatedAt", "cloneUrl", "canPush"}], "problems": [{"account", "code", "text"}]}`: all GitHub and Forgejo accounts asked at once, one that fails doesn't hide the others. The same repository through two accounts is one row, with the account that may push, else the older one. Private ones first, then by date, 30 in all.

15 searches a minute per user, then 429. GitHub allows [30 a minute](https://docs.github.com/en/rest/search/search), and each takes two. `query` is at most 256 characters. It is not logged.

| `problems`, or the whole answer | code | Text |
| --- | --- | --- |
| 401 | `conflict` | `SERVER no longer accepts the token of LOGIN` |
| Forgejo 403 | `forbidden` | `the token of LOGIN may not read repositories` |
| GitHub 403 or 429 with `x-ratelimit-remaining: 0` or `retry-after` | `limited` | `GitHub asks to wait a moment` |
| GitHub 422 | `invalid` | `GitHub doesn't understand this search` |
| anything else | `unavailable` | `SERVER can't be reached` |

A server's own error text is never passed on.

### Intake (controller)

New `POST /v1/git/repositories` `{user, query}` and `POST /v1/git/check` `{url}`. All with the client of section 6. By kind:

| | github | forgejo | git |
| --- | --- | --- | --- |
| Base | `https://api.github.com` | `SERVER/api/v1` | none |
| Check of a token | `GET /user`; if `X-OAuth-Scopes` is there without `repo`: `this token can't reach private repositories: it needs the scope "repo"` | `GET /user`, then `GET /repos/search?limit=1`. 403: `this token needs the permissions "user: Read" and "repository: Read and write"` | none; the server must answer, though |
| Commit address | `ID+LOGIN@users.noreply.github.com` | `email` of `GET /users/LOGIN` **without** the token; if there is none, `LOGIN@noreply.HOST`, Forgejo's default | none |
| Empty query | `GET /user/repos?sort=updated&per_page=30` | `GET /user/repos?limit=50`, sorted by us | |
| Query | as Paseo: `/search/repositories` twice, once with `is:private` | `/repos/search?q=Q&limit=30&sort=updated&order=desc` | |

401: `SERVER refused this token`. No answer: `SERVER can't be reached`. A private address: the text of section 6. The name for commits is `name` or `full_name`, else the login. `cloneUrl` is taken only if it starts with the server's address.

A token for reading only, or for public repositories only, can't be told apart when it is added. The dialog names the right settings.

**Why in the controller:** it already reads the accounts' Secrets. The gateway faces the browser and has no right to read them; it stays so.

## 10. What the user sees

### Accounts settings

A section `Git accounts` above the model accounts. Under it: `Your sandboxes use only the accounts you choose for them, and never see the token.`

- One row per account: icon of the kind, `LOGIN`, the server's host, `Used by dev, shop` or `Not used by any sandbox`; if the sign-in is over, `HOST ended this sign-in.` in red. Controls: `Sign in again` or `New token`, `Remove`.
- `Add Git account`, a dialog with two choices, `GitHub` and `Other server`:

| | Dialog |
| --- | --- |
| GitHub | button `Sign in to GitHub`, below `Paste a token instead`. Without the sign-in service only the token: `Create a fine-grained token on GitHub for the repositories your agents may use, with read and write access to contents and pull requests.` Link `Open github.com` |
| Other server | `Address` (placeholder `https://git.example.org`), `Token`. Help: `Forgejo: under Settings, Applications, generate a token with access to all repositories and these permissions: repository "Read and write", issue "Read and write", user "Read".` If the server isn't Forgejo, the field `User name` appears after `Add`: `This server also needs your user name. Its repositories can't be searched here; paste their address in New project.` |

`Token` is hidden. `Cancel`, `Add`. Afterwards: `Added LOGIN on HOST. Choose it for a sandbox under Access, or in New project.`

**Sign in to GitHub:**

1. `Agents in the sandboxes you choose can then read and change every repository this GitHub account can, private ones too.` `Cancel`, `Continue`.
2. `Enter this code on GitHub's page:` the code, `Copy code`, `Open github.com`. Below, with a spinner: `GitHub names the app "GitHub CLI". Waiting for you to finish there.`
3. As above. After signing in again: `Your sandboxes use it within two minutes.`

**Remove LOGIN on HOST?** `dev and shop can no longer reach its private repositories.` For a pasted token: `The token stays valid until you delete it on HOST.` For a sign-in: `To end it on GitHub too, remove "GitHub CLI" there under Settings, Applications. That also signs out gh on your own computers.` `Cancel`, `Remove` (red).

### Access of a sandbox

The button `Access` is always there. In the dialog, above the grants:

- `Git accounts`: per server with an account one select, `None` and the logins.
- `Git servers`: the opened hosts, each with a cross, and a field `Address` with `Open`. Below: `Agents in this sandbox can read public repositories there. Open only servers you trust: an agent can also send data to them.`

At the end: `All projects in this sandbox can use these. After saving, running agents may have to repeat a request.` The selects are also in New sandbox and in restoring, on `None`.

### New project

Base: `prj/design.md`, section 0a. This replaces its line "Search needs a sandbox that is on and signed in to GitHub".

**Search.** The plugin lends Paseo a search, the way patch 0013 takes the accounts:

```ts
export interface PluginRepositorySearch {
  /** False while the user has no Git account that can search. */
  available: boolean;
  /** As the host's own search answers; `account` says which one found it. */
  search(query: string): Promise<{ repositories: (GithubRepository & { account: string })[]; error: string | null }>;
  addAccount(): void;
}
```

- `useGithubRepositorySearch` (`searches.ts`) uses it in place of the host's search. `clone-tab.tsx` then no longer asks for a host that can search or clone. Debounce, list, rows and keyboard stay Paseo's. Without our plugin nothing changes.
- A row also shows `LOGIN · HOST` if the user has more than one Git account.
- Placeholder with an account: `Search your repositories or paste a Git URL`.

**A typed address** is looked at with `git/check` as soon as it is complete. `private`, `moved`: the text under the field, no Create. `unreachable`: a text, Create stays possible. `login`: `This repository is private or doesn't exist. Choose an account on HOST.`, with `Add Git account` if there is none; Create stays possible.

**Field `Git account`**, under `Repository`, in the open and not in `More options`. Shown once a repository is picked or typed and the user has an account on its server. A select: those accounts, and `None`.

| Repository | Set to |
| --- | --- |
| a result that is private or that the account may push to | the account that found it |
| a result of someone else, public | `None`: copying needs none |
| a typed address, `login` | the user's only account there; with several, the user chooses |
| a typed address, `open` | as a result, if the search finds exactly this address; else `None` |

What was changed by hand stays until another repository is picked.

**Sandbox.** What Create changes is said under `Sandbox`, and by the button:

| Sandbox | Line | Button |
| --- | --- | --- |
| new, with an account | `It will be called NAME and can use LOGIN on HOST.` | `Create project` |
| new, without | `It will be called NAME.` | `Create project` |
| has this account; or `None`, and the server is open already or is github.com | none | `Create project` |
| `None`, server not open | `Agents in dev will be able to connect to HOST.` | `Create project` |
| has no account on this server | `dev can't use LOGIN on HOST yet. All projects in dev will be able to.` | `Allow and create` |
| has another on this server | `dev uses OTHER on HOST. A sandbox has one account per server, so all projects in dev switch to LOGIN. To keep both, choose New sandbox.` | `Switch and create` |

`None` takes nothing away from a sandbox that has an account there.

**What Create calls** (replaces steps 1 and 2 of "Create" in the projects design, 4.1):

1. New sandbox: `api.create({name, profile, storage, grants, gitServers: [host], gitAccounts: [id]})`, still without `repository`. Its proxy has both from the start.
   Existing: one `api.patch(name, {…})` with what changes: `powerState: "On"` if stopped, `gitServers` with the host added, `gitAccounts` with the one for this server replaced. Nothing changes: no call. `host` is left out where an account covers it.
2. `projects.add({serverID, sandbox, kind: "clone", name, url, branch, accessChanged})`. `accessChanged` is true if step 1 patched one of the two lists.
3. As there.

If step 1 fails, nothing is created. **The worker** can't see when the new proxy is there; the home server has no way to our API. So with `accessChanged` it repeats after any failure but `exists`, every 5 s, for two minutes from its first try, and the page shows `Copying the code…` meanwhile. It goes on with the browser closed. `projects.retry` gets `accessChanged` too.

**In the list's place**

| Case | Text |
| --- | --- |
| no account | `Add a Git account to search your repositories, or paste an address.` Button `Add Git account` |
| no result and a problem | the problem, first letter large; button `Sign in again` or `New token` if the token isn't accepted |
| results and a problem | the results, and the problem as a line under them |

The button opens the dialog above; then the search runs again, and what was typed stays. Accounts off: Paseo's own `Paste a Git URL or owner/repo`.

### A project that couldn't be copied

Changes in `failure.ts` and in section 4.3 of the projects design:

- `signin` is now for every host: the test for github.com goes, and with it the code `private`.
- `blocked` (403): the server isn't open in the sandbox. If it is, the 403 came from the server itself, as for a token without the right (tried): then it is treated as `signin`.
- New `unreachable`, for `error: 502`: the server is down or on a private network. The page then asks `git/check` for the reason.

| Case | Text | Controls |
| --- | --- | --- |
| `signin`, the sandbox has no account there, the user has | `The code couldn't be copied. If the repository is private, SANDBOX needs an account on HOST.` | select of the accounts, `Allow and try again`, `Try again` |
| `signin`, the user has none there | the same | `Add Git account`, `Try again` |
| `signin`, the sandbox has one | `HOST didn't accept LOGIN for this repository.` | `Sign in again` or `New token`, `Try again` |
| `blocked`, HOST not in the sandbox's lists | `SANDBOX may not connect to HOST yet.` | `Open HOST and try again` |
| `unreachable`, private address | the text of section 6 | `Try again` |
| `unreachable` | `HOST can't be reached.` | `Try again` |

`Allow and try again` and `Open HOST and try again` do the `PATCH`, then `projects.retry` with `accessChanged`.

### What goes

- The GitHub entry in `signin/signin.ts`, `GitHubDialog`, the `GitHub` button on a sandbox's card, `wantsGitHub`. "GitHub sign-in" in the texts about what a sandbox's projects share becomes "Git accounts".
- `KAW_CLONE_SCRIPT` in the session container, which only `kaw-github-login` used.
- For an old sandbox whose repository wasn't cloned: `The repository isn't in this sandbox yet. If it's private, choose an account under Access and restart the sandbox.`

## 11. Migration

- **No account is chosen for any existing sandbox.** After the update the user adds an account once and chooses it for each sandbox that needs one. Until then private repositories don't work in a restarted sandbox. The release notes must say so.
- Running sandboxes keep their login until their next start. `accountsApplied` also says "restart needed" if an account is chosen and the pod lacks `KAW_GIT_ACCOUNTS`. `missingVariables` must leave out `GH_TOKEN` and `KAW_GIT_ACCOUNTS`, or every sandbox would ask for a restart.
- At that start the old login is revoked if GitHub can be reached, else only deleted from the disk. A stopped sandbox and a kept disk hold theirs until they start. Whoever wants them all gone at once removes "GitHub CLI" on GitHub first.
- All proxies are replaced once by the update, as `denyCIDRs` gets two more ranges.

## 12. Tests

- **Proxy, with real iron-proxy and real Forgejo** (`test/git-accounts.sh`, Docker, from `gh/lab`: `fj.sh`, `fjapi.sh`, `mkconf.py`, `mkopen.py`, `dns.py`; for GitHub `img/standin.py`, `run.sh`): private clone, push, API; **no answer to an LFS request holds the token, also not in Base64**; two servers with one stand-in; user name and token; a server without an account: clone works, push, API and pages don't; every name of `dns.py`, the changing one too, never reaches inside; other port refused; listed private address and own CA; new token without a restart. The proxy's file comes from `ProxyConfigs`. Forgejo needs to finish setting up its database before the first command, or SQLite says `database is locked`.
- **Render:** none, one and two accounts; servers alone; accounts off; a grant with `GH_TOKEN`; the Secret only in `tls`, never `session`; a new token doesn't change the hash, another account does; the git file with a name full of quotes and backslashes, read by real git.
- **Controller (envtest):** another user's account, a removed one and a second on one server are never mounted and don't stop the sandbox; Git accounts never reach LiteLLM, also in the sweep; `Ready` while LiteLLM is down.
- **Renewing:** due and not due; service away; GitHub away (old token, exit 0); lost answer asked again; ended; a crash before the write; both values in one write, before the annotation; not twice at once.
- **The controller's client:** the tests of `lab/guard`, and that no other client takes a typed address.
- **Intake, with a stand-in:** for each kind wrong token, missing permission, errors of the search, order and doubles; Forgejo recognised, others not; Forgejo's hidden address never ends up in `commit`; every `state` of `git/check`; no token in log or answer.
- **Gateway:** foreign ID, two on one server, with such a grant; every refused address of section 6, `publicHost` among them; a request without the header or from another origin opens nothing; limits.
- **Chart:** each refused value; the policy with and without `addresses`.
- **Sign-in service, with a stand-in `gh`:** both kinds of token, refused, cancel, timeout, refresh. Once with the real `gh` against `lab/ghs.py`.
- **Image:** old login and its commit name removed with and without a reachable GitHub, other hosts and a name of the user's own kept; start not held up. A command run by Claude Code and by Codex, and Paseo's own clone, have the stand-in.
- **Browser, computer and phone:** sign in, add, choose, change, remove; a typed public address without any account into a new and a running sandbox; every row of the tables in New project; two accounts on GitHub; `signin` and `blocked`, allow, goes on by itself, also with the browser closed.

**On the cluster, with real accounts**

1. One renewal with an expiring token: how long the gap is, and whether the old token really ends at once.
2. The owner's Forgejo: what its name leads to inside the cluster, then account, search, private clone, push.
3. How long after `Allow and create` the clone works. How long a new token takes.
4. Whether a sandbox in gVisor sees the changed commit name without a restart.
5. From a terminal in a sandbox: gateway, home server and controller can't be reached, directly or through the proxy.
6. A fine-grained GitHub token: check, search, clone. Whether GitHub's search says `permissions`; if not, a row counts as `canPush` when its owner is the login.
7. Whether GitHub's LFS answer repeats the token.
8. How Paseo's own GitHub features behave in a sandbox without an account: they now get a 401 instead of "not signed in".
9. A private repository of an organisation with app restrictions, and one with SAML.

## 13. Order of work

One release, in this order; the first can go out earlier by itself.

0. **A trial with a real GitHub account, by the owner, before the sign-in is built.** In a container, so that their computer's own login isn't touched, with gh 2.108:
   - `gh auth login --web --no-expiring`, then `gh auth status`: does it give a token that doesn't expire?
   - `gh auth logout`, then `gh auth login --web`: does `~/.config/gh/hosts.yml` hold a `refresh_token`?
   - If so, set `expires_at` in that file to a time in the past and run `gh auth token`: a new token, and `gh api user` works with it?
   - `gh auth logout`.

   Both kinds failing would leave the administrator's GitHub App as the button. Typed servers and pasted tokens don't depend on this.
1. **Servers by typing:** `gitServers` in the spec, API and proxy, `denyCIDRs`, `git/check` with the guarded client, `Access`, New project with typed addresses, `blocked` and `unreachable`. The chart's `accounts.gitServers`.
2. **Accounts:** data, intake, proxy, sandbox, settings, choice in `Access` and New project. GitHub with the button and with a token, the others with a token. Renewing. With it the old sign-in goes and old logins are removed, since `gh auth login` refuses to run beside `GH_TOKEN` (tried).
3. **Search** over the accounts in New project.

`accounts.gitServers` works without `accounts.enabled`, as step 1 does.

