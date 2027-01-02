# One Paseo server with OIDC: does it hold?

A trial for [0047](../adr/0047-one-paseo-server-with-its-own-sign-in.md), 2 Jan 2027, on unmodified Paseo 0.23.3: one server with access control on, two accounts, two connected hosts, a throwaway sign-in plugin and a small OIDC provider. Clients: the 0.23.3 web app on another origin (for the store app), the server's own web app, the CLI. Not tried: a native app, a real Authelia, TLS. "Source" marks what was only read.

## In short

- **Sign-in works with the unmodified app**, in a plugin alone. The first time needs a QR code or a pasted link; later sign-ins are one button and "Retry".
- **Users are not kept apart today.** Each account saw and worked in the other's sandbox. That was expected and can be changed in the fork.
- **An empty scope is not enough to shut the shared server.** It stops files, terminals, agents and projects there, but leaves two holes, and through one of them everybody reaches every sandbox. The fork needs a list of what is allowed, and everything else refused.
- So the plan doesn't fail, but rests on that change. An estimate: 300 lines in seven files, without tests.

## 1. Isolation

**Seen by the other account:** all hosts with name, state and internal address, and full use of them; the names and avatars of all accounts; the server's configuration and plugins; labels of workspaces. Refused: sessions, other people's devices, renaming others, adding hosts.

**With an empty scope** (`projectIds`, `workspaceIds`, `pathPrefixes` all `[]`, set at each admission), on the shared server:

- Refused: terminal, listing, reading and writing files, downloads, creating projects, workspaces, agents and schedules, cloning, importing, diagnostics.
- Work in a connected sandbox went on unchanged: files, workspaces, a terminal that ran.
- **Hole 1: the network tunnel.** `network.tunnel.create_ticket` ignores the scope. Ann opened a connection from the server to Bob's sandbox and got the answer to a health check. Sandboxes trust whoever reaches them, so this way leads to full control. Only the cloud's metadata addresses are barred; private ranges aren't (source).
- **Hole 2: a link as another server.** `hosts.link.open` starts an inner session without the account and **without the scope**. Ann read `/etc/passwd` and ran a command beside `hosts.json`. It is shut if the plugin refuses accounts it doesn't know, which is easily forgotten: it then sees the account as "system".
- **The plugin fails open** (source): if its hook throws or takes 30 seconds, a saved device gets in without scope or check, unless the plugin is marked as required; if it isn't loaded, always. So the shutting belongs in the server, as a setting, not in what a plugin hands out.
- Also open: registering a browser, uploading files (source), starting programs of the agents to list their models, speech, changing everybody's labels (source).

### All 291 requests, for an account with reading, writing, managing workspaces and schedules

| | Requests | Now | Needed |
|---|---|---|---|
| Server-wide, refused by permission: settings, plugins, hosts, relay, MCP, accounts, hub | 67 | refused | the same |
| Local work: `agent.*`, `checkout*`, `fs.*`, `file_*`, terminals, `workspace.*`, `project.*`, `schedule/*` except lists | 138 | the scope checks a place that is *named*; a request without one passes, such as recent sessions and usage reports, which answered (empty) | refused |
| **Ways around:** `network.tunnel.create_ticket`, `hosts.link.open`, `hosts.link.ack` | 3 | **open** | refused |
| Local means: `browser.*`, `file.upload`, dictation and voice, `list_*`, `provider.*` and snapshots, `project.suggestions`, `agent.skills.get_status`, GitHub search, live heartbeats, `abort_request` | 28 | open | refused, or an empty answer where the app asks at the start |
| Routed: `hosts.list`, `hosts.route.open`, `.frame`, `.close` | 4 | all hosts | own hosts only |
| Server-wide for reading, and labels: `access.*` of oneself, configuration, status, usage, plugins and their calls, push token, `workspace.label.*` | 23 | open | accounts: only oneself; configuration: a short answer; labels: refused; push token and plugin calls: per account |
| `chat/*` and `loop/*`: no code answers them any more | 12 | open | refused |
| Harmless: `ping`, subscriptions, lists that the scope empties | 16 | open | the same |

### The change in the fork

| File (`packages/server/src/server/`) | What | Lines |
|---|---|---|
| `connected-hosts/index.ts` | A saved host has an owner. Checked in `list`, change events, `add`, `update`, `remove`, `openRoute`. The limits of 128 hosts and 128 open routes **for the whole server** must go up. The owner gets full rights through a route to their own host, see below. Whoever adds a host states its server ID, see below | 120 |
| `connected-hosts/session.ts` | passes the account; no `plugin.*` to sandboxes | 30 |
| `session/session-scope-guard.ts` | the list above as a mode "only routed": what isn't named is refused, so a new request of Paseo's is shut until somebody sorts it. The compiler asks for it, as for the table that is there | 60 |
| `websocket-server.ts` | no links from accounts, no tunnels; the same check for tickets | 25 |
| `agent/host-operations/index.ts` | the agents' tool `list_hosts` has the same view of all hosts | 15 |
| `access/internal/store.ts`, `access/index.ts` | an account lists only itself; tells the sign-in plugin whether a device has a saved sign-in | 25 |
| `session.ts` | hands the account on | 10 |

The owner of a host can be a key in the metadata it has already, so the protocol of the app doesn't change. Our plugin's own state (projects being set up) has to become per account.

**Rights in one's own sandbox** (source): a route carries the rights held on the shared server, and nobody is to have `daemon.manage` there. Without the change above users lose, in their own sandboxes, signing agents in, the switches of agents, speech models and every setting of the sandbox's Paseo.

**A sandbox names itself** (source): hosts are found by the server ID that the sandbox states. One that claims another user's ID before that sandbox first connects locks it out (`duplicate_host`). So the platform has to state the ID when it adds the host, which Paseo can't take today.

**Adding hosts:** with access control on, host sync can't use the local port without a credential. It has to use the server's private socket, as this trial did, or the platform gets a service account.

**What stays:** the one server holds open connections to all sandboxes without a password. A hole in it reaches everybody's, and the network no longer stops it, as it does with a server per user. A credential per sandbox wouldn't help, since the server would hold them all. What would help is the user's own token on each request, checked in the sandbox.

## 2. Sign-in

**What a plugin sees** of a connection: origin, host, address, user agent, client ID and type, all headers, the same after Retry. **The cookie arrives** from the web app on the server's own origin, and none from another origin or the CLI. It doesn't see the device's key or whether the device has a saved sign-in.

**Adding the server by its address:** refused with the plugin's sentence, but **without a button**, and nothing is saved. The button exists only for a host that is saved (workspace, settings). So the first sign-in starts on the web page, not in the app.

**Candidate (b), an invite at the end of the sign-in: works, recommended.**

1. On the web page the user signs in, and gets a link and QR code with an invite, for one use and 2 minutes. A plugin can create the account and the invite.
2. The app takes the scanned code or pasted link, and keeps a sign-in of its own. On the phone itself a *tap* opens the app only for links of the form `paseo://…#offer=`, which always name a relay; `#connect=` does too (source). For a direct address it is scanning from another screen, or copying.
3. At each connection `access.admit.before` asks the provider with the refresh token. If refused, the app shows "Your sign-in has ended" with **Sign in** and **Retry**. After signing in, Retry was enough: no new invite, nothing to copy. The app didn't go on by itself within 12 seconds.

- An invite for a host the app has already is taken without trouble. One for *another* account switches the app to it without a word.
- The plugin has to let every unknown device pass on to Paseo's own refusal, since it can't tell it from one with a saved sign-in. Otherwise saved ones are refused for ever (seen). So a stranger reads "Invite required" without a link, until the fork tells the plugin.
- Two questions at once spend the same refresh token where it changes each time. They have to share one (seen). The tokens were only in memory here. In earnest they are on the server's disk, every user's in one place, encrypted with a key from a Kubernetes secret.

**Candidate (a), a cookie, or the link's state matched at Retry:** the cookie is right for the server's own web app, and worked. Matching Retry to the state is **not safe**: somebody can send the link of their own refusal to a victim, whose sign-in then lets the sender in. The client ID can't prevent it, and the app shows the same one to every server. By design, not tried. With (b) the invite goes to whoever signed in. The reverse, luring a victim into the attacker's account, stays possible in both; an opened link asks first.

**A user disabled at the provider:** the plugin asked every 5 seconds, ended the sessions at once, and the app showed the sheet within a second of that. Without such asking, a session lasts until it reconnects or `expiresAt`. Every minute is enough.

**Authelia** (source): refresh tokens need `offline_access` and last 90 minutes by default, so the client needs a longer span. In 4.39.28 the code that renews a token **doesn't look at the user**; the main branch refuses a disabled or deleted one. So after each renewal ask `userinfo`, and count a missing group as refused: for a user it can't find, 4.39.28 still answers, with fewer claims. To be tried with a real one.

**Where the callback goes:** no route in Paseo is needed. A plugin is a Node process and can listen on a port of its own (done so here); the ingress sends `/auth/*` there. Reachable from the internet before sign-in: the files of the web app, `/api/health`, the WebSocket up to the first message (15 seconds), `/api/files/download`, `/api/terminal-activity` and `/_internal/mcp/agents` with tokens of their own, `/mcp` and `/oauth/*` if Paseo's MCP server is on, and `/auth/*`. The plugin's port must be reachable by the ingress only. Limits per address belong in the ingress.

## 3. Before building

1. The fork's list and hosts with owners, with this trial's attacks as tests, first of all the tunnel, the link and a false server ID.
2. Then the adversarial review 0047 asks for.
3. To decide: is scanning or copying once per phone acceptable? A tap would need either a change in Paseo's app, which upstream would have to take, or a relay address in the link.

## 4. The review, 2 January 2027

A second reader went through the plan and Paseo's source, without running anything. Verdict: **build differently**. One address, one sign-in and one release, but behind them one Paseo for each user, made by the controller as today, and OIDC in our gateway instead of in Paseo. The owner decides.

**Against one server for all** (checked again in the source where marked ✓):

- Paseo calls shared hosts experimental ✓, and its `docs/permissions.md` says that limits to workspaces "cannot ship until every read and observation enforces the boundary" ✓. The code is from 21 December ✓, and the patch would sit in `session.ts`, which changed 183 times since October ✓.
- The 300 lines above are for isolation only. Missing: messages that go out to everybody (`hosts.changed`, `daemon_config_changed`, `access.accounts.changed`), limits per user, the answer to "Add project", OIDC itself, the store of tokens. Two to three times as much before OIDC, by the reviewer's judgement.
- Any unhandled error ends the process ✓ and with it everybody's view. 128 open routes are for all users together ✓. So one user, or one hostile sandbox, can stop the others.
- A hole reaches everybody's sandboxes, and the server would hold everybody's refresh tokens.
- T3 would need its own sign-in by OIDC again.

**How one address can lead to each user's server:** links with a relay carry the server's ID in the address before any message ✓ (`/ws?serverId=…`). The gateway leads them to a small relay beside that user's server, as tried in [phone-app.md](phone-app.md). Only such links open the app by a tap. A wrong ID reaches a server that refuses.

| | One server for all | One for each user, behind one address |
|---|---|---|
| Changes in the fork for it | many, in the busiest files | about 15 lines, needed in both |
| A hole reaches | every user's sandboxes | one user's |
| Memory | one server | about 0.5 GB each (one sample in the cluster with 0.22.4, the whole pod; requested are 288 MB) |
| Existing users | hosts, settings and browser state move | nothing moves |
| The wish as said | to the letter | nobody manages more than one, but several run, and OIDC is in the gateway, not in Paseo |

In both, the home server needs a narrow right to ask the platform for its user: list, start and stop sandboxes, and make a project with the defaults. With a server for each user it covers that user only.

**Identity:** the gateway knows users by name. Authelia's `sub` is another value; the name is `preferred_username`. With `sub` everybody would start anew.

**Not tried in either:** the app on a real phone, the "Sign in" button over a relay, a real Authelia.
