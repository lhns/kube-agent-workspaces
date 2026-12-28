# T3 Code as a second frontend: findings and design

State: 27 December 2026, T3 Code v0.1.18 (`54edf6af`), kube-agent-workspaces `b6e329b`, workspace image `dcb3dae`. Nothing here is product code. "Tried" means run in containers with a stand-in model server, no real account and no cluster. Pictures are in `shots/`, the scripts of the trials in `work/`.

In this document "T3" is the upstream project. Code, chart and paths call it **`secondUI`** / `second-ui`; what users see is a name of our own (question 1).

Revised after the review of 27 December: a host of its own for the sandboxes, both servers in one container, only the account's models, a neutral key.

## 1. Result

It works, with little change to T3:

- The **unchanged release binary** runs in our sandbox image: uid 1000, no capabilities, read-only root, under gVisor, on a CPU without AVX2.
- An **account is a provider instance** in T3's settings file. T3 watches the file: a second account answered 2 s after it was written, a thread switched between two accounts, and removing one account did not break off an answer of the other. That is spec A3 and A9 almost for free.
- **One web app for all sandboxes** worked behind a stand-in for sign-in proxy and gateway, with no home server, no pairing and no token in the browser. It took **7 edits in 6 of T3's files plus two small files of ours**.
- **All traffic of sandboxes goes to one host of its own**, without the user API. With the gateway's rules a hostile server broke none of 29 assertions. With the rules switched off it still could not touch the user API; on a shared host it read the CSRF token and changed things.

What it costs: T3 changes fast (2,398 commits from v0.1.17 to v0.1.18, one week), everything we add to its interface has to be built a second time, and each running sandbox needs about 300 to 700 MB more.

**Recommendation:** build the thin slice (section 5). Then do the shared backend work (step 2), which also makes Paseo simpler. Decide on full parity after using the slice for a while.

**Needed first:** the filter that lets Claude Code 2.1.354 through is on main since 27 December. `live-accounts` must be on main for the pod part (section 5).

## 2. What was tried

| # | Claim | How | Result |
|---|---|---|---|
| 1 | Runs as a sandbox does | release `t3-0.1.18-linux-x64.tar.gz` (checksum verified) in the workspace image, `--user 1000 --cap-drop ALL --read-only`, home and workspace as volumes | ready, all four agents found |
| 2 | gVisor | `runsc do`, systrap, gVisor's own network, inside a container of ours; Docker's own runtime was not touched | ready in 10 s; Claude and Codex answered |
| 3 | No AVX2 | QEMU Westmere, as in `test/no-avx2-emulated.sh` | server ready; pty, ffi-rs, koffi, onnxruntime and tree-sitter modules load. Speech modules not tried |
| 4 | Calls by itself, as shipped | DNS and TLS caught by a sink | `ingest.t3.codes`, `raw.githubusercontent.com`, `registry.npmjs.org`, `api.anthropic.com`, `github.com`, `api.github.com`, `chatgpt.com` |
| 5 | The same with our policy | only Claude on, 32 minutes, idle, no browser on it | **nothing** |
| 6 | What is left with all agents on | each agent run alone, without T3 | the agents' own calls: omp 7 model catalogs, Codex `github.com`, `api.github.com`, `chatgpt.com` |
| 7 | Session without pairing | a fixed credential through `--bootstrap-fd`, `--mode web` | can be exchanged any number of times; a wrong one gets 401 |
| 8 | One app, two servers | `work/front.js`, `work/patch/` | both connected; browser held only the sign-in cookie |
| 9 | Another user, or no sign-in | same | 404 and refused WebSocket; 302 |
| 10 | One host per sandbox, stock client | request from another host | arrives without the sign-in cookie, so the proxy turns it away. With `credentials: "include"` it arrives: row 21 |
| 11 | Hostile chat, HTML render, files | outside images, scripts, navigation, `fetch`, CSS; with and without the policy | with: outside saw nothing. Without: 6 requests arrived |
| 12 | Hostile server on the port | HTML, script, worker, service worker, redirect, `Set-Cookie`, `Clear-Site-Data` | with: all refused. Without: its script ran on our origin and removed the sign-in cookie |
| 13 | Terminal | OSC 52 read and write | both ignored |
| 14 | Accounts | two Claude, two Codex, OpenCode, omp; tokens read at the stand-in | all answered, each with the right stand-in token |
| 15 | Filter | T3's real requests replayed through `kaw_filter.py` | main refuses Claude's; the pending one passes all |
| 16 | Both servers in one sandbox | Paseo and T3 in one container, same project, one worktree | both answered; no clash |
| 17 | Phone | 390x844, touch | list, thread, sending, model choice work; no sideways scrolling; usable after 3.8 s |
| 18 | Carrying changes | 4 small changes from v0.1.17 to v0.1.18 | 2 clean, 2 conflicts (section 3.8) |
| 19 | Own name | text replaced in the finished build | no "T3" on the pages looked at, in English and German; translations intact |
| 21 | One host for all sandboxes | real Authelia 4.39 and Caddy with TLS, `app.`, `boxes.` and `auth.site.test`; Chromium and WebKit | list, chat, render, upload, pictures, large file work; one more rule in Authelia; without it nothing connects |
| 22 | Hostile server, 29 assertions | `work/x5.py`, all four layouts | table in 3.3 |
| 23 | Gateway as the client of a hostile server | redirect, endless, slow and header-breaking answers to the token request | 502 in at most 5 s; nothing followed |
| 24 | Both servers in one container | T3 killed with `kill -9` while both answered; memory guard; Paseo ended | Paseo's answer completed; T3 back in 8 s and finished its thread; its agents were gone at once; the guard restarted only its own process; the container ends with Paseo |
| 25 | Account written while it runs, under gVisor | setup from inside the sandbox | used at once, 10 s with the answer |
| 26 | Only the account's models | T3's settings | exactly the four of the account, no "Show more"; a model of another vendor with levels of its own works |
| 20 | Narrow session | gateway asks for fewer scopes | "Providers" becomes read-only, sharing shows nothing; chat works |

**Measured by the coordinator on the cluster:** two containers of one pod see each other's files at once, but file locks don't hold between them under gVisor, and a SQLite WAL database written from both was damaged.

**Not tried:** the administrator's own reverse proxy; Safari itself (WebKit was); the PDF, Office and EPUB viewers and MCP apps; the agents on a real node without AVX2; what gVisor does at the pod's memory limit; T3's calls while a browser uses every settings page.

## 3. Answers

### 3.1 Running it, and switching off what it does by itself

| What | Switch |
|---|---|
| Usage data, relay traces | policy `limits.telemetry: false`; also `T3CODE_TELEMETRY_ENABLED=false`, `DO_NOT_TRACK=1` |
| T3 Connect, linked machines | policy `limits.connect: false`, `limits.linkedEnvironments: false` |
| Updates of T3 | policy `limits.updates.mode: "off"`; web mode has no self-update |
| Updates of agents, model list from GitHub, npm | policy settings `enableProviderUpdateChecks`, `autoUpdateProviders`: false, locked |
| Agent's browser, preview tunnel, devices | policy settings `enableAgentBrowserAccess`, `enablePreviewTunnel`, `enableAgentDeviceAccess`, `enableDeviceSupport`: false, locked |
| Webhooks, guest links, feedback, cookie import | policy `webhookTasks`, `browserCookieImport`: false; settings `guestSharingEnabled`, `agentFeedback.mode: "off"` |
| Other vendors' agents | policy `limits.providers.allowedDrivers` |
| Chromium (120 MB) for a browser tab the **user** opens, speech models, installers | **no switch found**: they start on a click. The button goes in our build, and the sandbox can't reach the hosts |

The file is `/etc/t3code/policy.json`, owned by root. **It binds only T3's own server.** An agent can stop that server and start another program on the port. So the policy is for tidiness; what must hold is in the gateway, the network rules and our web build.

### 3.2 Reaching a sandbox

Three names in front of the one gateway, all behind the sign-in proxy:

| Host | Serves | Never serves |
|---|---|---|
| today's | Paseo and the user API | |
| the second UI's | its web app and the user API | bytes of a sandbox |
| **the boxes' host** | only `/<sandbox>/…` of the caller's own sandboxes | the web app, the user API |

- **Our image serves the web app**, never a sandbox. The gateway looks the sandbox up among the caller's own, as the user API does; everything else on the boxes' host is 404.
- **Edits in T3:** 7 exact replacements in 6 files. Two belong to the list of sandboxes, four keep the path of an address, one loads our file in a web worker. The extra host costs only that last one and `credentials.ts` (15 lines of ours), which has `fetch` **and `XMLHttpRequest`** send the cookie to the other host. T3 uploads with the latter; without it uploads failed.
- **Our list decides who is who.** T3 sorts sandboxes by the ID their server states. A hostile one could state another's and be sent its messages, so `environments.ts` takes the ID from the user API and drops a server that states another.
- **CORS** comes from the gateway: exactly the web app's origin, with credentials. It answers `OPTIONS` itself, on that host only, with constants, before it knows a user, and never forwards one. A POST and a WebSocket need that `Origin`.
- **The gateway signs in at the sandbox** with a constant credential, given to the server through a file descriptor, and adds the session to requests and the WebSocket. The credential is no secret and needs to be none: only the gateway reaches the port (below). The gateway still reads no Secret.
- **It renews by itself.** After a restart of a sandbox the old session is refused once, and T3's client then gives up until something wakes it.
- **No home server.** The list comes from `GET workspaces`, which also names the boxes' host.

**What the administrator sets up**

1. Two DNS names with certificates, leading to the same gateway as today's.
2. The sign-in session for the domain above all of them (Authelia: `session.cookies[].domain`), and the same access rule for both.
3. One more rule, before that one: `domain: <boxes' host>`, `methods: [OPTIONS]`, `policy: bypass`. A browser never sends cookies with a preflight, and Authelia answers it with a redirect, which browsers refuse.
4. No CORS or framing headers of the reverse proxy's own on the boxes' host.

The chart's README shows this for Authelia, and the gateway logs a hint when it gets no preflight on that host though the web app is open.

**The gateway as a client of a server it can't trust**

- No redirects, neither for its own requests nor when proxying.
- Its own requests (token, session): 5 s in all, 64 KiB, status 200 and JSON only; the token must be 1 to 4096 characters of `A-Za-z0-9._~-`.
- When proxying: 30 s to the first byte, headers up to 32 KiB, bodies streamed and never held, at most 64 requests at once per sandbox. Of a WebSocket's answer only the `101` and its own headers go back.
- **What goes on is a list, not what is left:** `Accept`, `Accept-Language`, `Content-Type`, `Content-Length`, `Range`, `If-None-Match`, `If-Modified-Since`, `User-Agent`, T3's protocol header, `Sec-WebSocket-*`. So no cookie, CSRF token, `Origin`, `Referer`, `Remote-*` or `X-Forwarded-*`, and the browser's `Authorization` is replaced.

**Network**

- A network of its own, `boxes`: the gateway joins with `egress`, sandboxes with `ingress`. Not the network `gateway`, so sandboxes and home servers never share one.
- What keeps a sandbox in is not kube-vnet alone: the chart's NetworkPolicy `…-sandbox-egress` lets pods of the role `sandbox` connect to pods of the role `proxy` and nothing else. So the gateway, home servers and other sandboxes stay closed even if a network is wired wrongly. It must not be changed for this.
- Home servers stay limited to port 6767, so they can't use the constant credential either.
- **Check:** not in `hack/e2e.sh`, as kind has no kube-vnet and shows nothing. In `test/e1-isolation.sh`, on the cluster, from each sandbox: `shut` for the gateway's Service and pod on 8080 (**missing today, worth adding now**), the web app's pod, port 3773 of the other sandbox and of a home server; from each home server: `shut` for 3773 of its own sandbox. Counterpart: the gateway reaches 3773. A render test pins the two labels.

### 3.3 Safety X1

What an environment can put before the browser: chat Markdown (images, raw HTML, links, Mermaid, math, highlighted code), HTML renders, MCP apps, previews of HTML, SVG, PDF, Office, EPUB and fonts, terminal output, project and provider icons, themes, names and titles, toasts, and every answer of its server. An agent can replace that server, so none of its own protections count.

**Same origin or a host of its own.** The same hostile server, tried on both:

| | Rules on | Rules off |
|---|---|---|
| Same origin as app and user API | holds | its page ran on the app's origin, **read the CSRF token and changed things through the user API** (6 of 6 tries), read other sandboxes |
| **Own host** | **29 of 29 hold** | its page ran, **the user API refused it**, it read the user's other sandboxes |

In both, with the rules off, its `Set-Cookie` replaced the sign-in cookie, which signs the user out.

**Recommendation: the host of its own.** One mistake in the rules then costs the user's sandboxes, which the agents of one of them attack, and not their Git accounts, opened servers and disks. It also makes the app's policy simple: `script-src 'self'` means our bytes only, with no reliance on paths, which browsers ignore after a redirect. The price is two DNS names instead of one and one rule at the sign-in proxy. A host **per** sandbox would also part sandboxes from each other; it needs a wildcard name and certificate, and can come later without new edits in T3.

**The rules, and what each is for** (boxes' host unless said otherwise)

| Rule | Against |
|---|---|
| No app and no user API there, everything but `/<own sandbox>/…` is 404 | using them from a sandbox's page |
| `Content-Security-Policy: default-src 'none'; style-src 'unsafe-inline'; img-src data: blob:; font-src data:; media-src data: blob:; form-action 'none'; base-uri 'none'; frame-ancestors APP; sandbox` | its pages running anything, sending data out, or being on that host's origin at all |
| Navigation (`Sec-Fetch-Dest: document`) is answered as a download | opening its page as a tab |
| `Sec-Fetch-Dest` only `empty`, `image`, `iframe`, `audio`, `video`, `font`, `document` | use as script, module, worker, service worker, style sheet |
| A list of headers that pass: type, length, encoding, `ETag`, `Last-Modified`, ranges, disposition | `Set-Cookie`, `Clear-Site-Data`, `Alt-Svc`, `Strict-Transport-Security`, `Service-Worker-Allowed`, `Link`, `Refresh`, `Use-As-Dictionary`, `Speculation-Rules` and what comes next |
| `nosniff`; `Cross-Origin-Resource-Policy: same-site` | taking one type for another; use by other sites |
| Our own `Cache-Control`: `no-store`, for `/api/assets/` `private, max-age=3600` | storing for others or for ever |
| Redirects refused | leading a request elsewhere |
| CORS and `Origin` for the web app only | other sites acting for the user |
| Paths of a list: `/.well-known/t3/environment`, `/ws`, `/api/auth/session`, `/api/auth/websocket-ticket…`, `/api/assets/…`, `/api/attachments/…`, `/api/projects`, `/api/projects/mutate`, `/api/orchestration/…`, `/api/pull-requests/diff` | T3's sign-in, sharing, webhook and device routes. From the source and the trials; the slice confirms it |
| App's host: `script-src 'self' 'wasm-unsafe-eval'` and hashes; `worker-src 'self' blob:`; images, media and connections also to the boxes' host; `frame-src` that host and `blob:` | anything that isn't ours running in the app; data going to a third host |

**What this breaks:** renders and HTML previews are static, as in Paseo: charts drawn by a script stay empty, and "content decides the height" falls back to the size the agent gave. Outside images show "Image unavailable". MCP apps don't work. See question 3.

**The safety test** has three parts, each with a control that must fail with the rules off:

1. *Content:* chat with outside image, raw HTML, script link, Mermaid with a link and an image, SVG with a script; an HTML render and an HTML file that load, `fetch`, refresh and navigate; SVG, Markdown, PDF, Office, EPUB and font viewers; terminal OSC 52 both ways and OSC 8 links with `javascript:`; project icon and theme. Nothing reaches the outside.
2. *Hostile server:* the 29 assertions of `work/x5.py`. The app can't use its bytes as script, module, `import()`, worker, module worker, service worker or style sheet, also not through its redirect to a path of the app or to the outside; its page doesn't run as tab, popup or frame, learns no CSRF token and changes nothing in the user API (counted at the API); cookies are the same before and after, also after its WebSocket; no service worker; nothing but listed headers; nothing stored as public or immutable; the app's own page unchanged; no app and no API on the boxes' host; another site's request refused; the app works beside it and it can't pose as another sandbox; it was sent no cookie, identity, CSRF token or address. **The control needs a quiet attacker**: one that sends `Clear-Site-Data` signs the user out first and hides the rest.
3. *Gateway as client:* redirect, slow, endless and header-breaking answers (`work/x6.py`), as Go tests.

No counterpart is needed to Paseo patch 0004 (clipboard): T3's terminal does neither.

### 3.4 How far configuration goes

| | Without a fork |
|---|---|
| Accounts for Claude | yes: `driver: claudeAgent`, `ANTHROPIC_BASE_URL`, `ANTHROPIC_AUTH_TOKEN` with the stand-in. All share `~/.claude`, so threads switch |
| Codex | yes: shared `homePath`, own `shadowHomePath` per account, model provider in `launchArgs`. Threads switch |
| OpenCode | yes: one instance; accounts are its providers in our existing `opencode.json` |
| omp | yes: `acpRegistry` with `source: local`, `omp acp`. T3's Pi driver wants Pi itself. Our `omp-litellm.js` needs LiteLLM's variables in the server's environment |
| Adding, changing, removing while it runs | yes, by writing the settings file |
| Name and state | `T3CODE_ENVIRONMENT_LABEL`, file `environment-id` written before the first start |
| Sign-in pages hidden, providers read-only | yes, by the scopes the gateway asks for |
| List of sandboxes, their state, New project, one remove dialog, accounts page, own name | **no**: needs our build of the web app |

**Only the account's models (A7).** T3 adds its own list of Claude models to every Claude instance; 16 in v0.1.18. Its settings can hide them per instance:

- `providerModelPreferences["kaw-claude-<id>"].hiddenModels` = T3's list minus the account's models, `modelOrder` = the account's. The list is T3's `model-manifest.json`, taken from the same tag when the image is built; it can't change by itself, as the update from GitHub is off.
- A model T3 doesn't know goes to `config.customModels` with its levels (`optionDescriptors`, `id: "effort"`), from `efforts` and `defaultEffort` of the list of accounts. Tried: the chosen level arrives in the request.
- Codex and OpenCode offer only what our catalog file and `opencode.json` list; omp what its extension lists.
- A new T3 release may know more models, so the image's test compares what each instance offers with the account's list. Whoever unhides one in the settings gets the filter's refusal: the key only calls the account's models.

**Accounts while it runs (A9).** `setup.js` makes everything from `/etc/kaw/accounts/accounts.json` (ADR 0038): one instance per account and harness, `CLAUDE_CODE_AUTO_MODE_SERVER=0` and no web search unless `atAnthropic`, as `litellm-setup.js` does. The file has to be **read every 2 s**: in gVisor no event tells of a change from outside. T3 does notice what `setup.js` then writes, as that comes from inside (tried in gVisor). T3 writes the same settings file for the user, so `setup.js` changes only keys that begin with `kaw-`, renames into place, and reads again afterwards, as `accounts-live.js` does.

A thread of a removed account says `Provider instance "…" is disabled for project <id>`: against R6, needs a sentence and a button.

### 3.5 What our Paseo server half does, and where it should go

| Job today | For T3 | Move to |
|---|---|---|
| `hostsync.js`: list of sandboxes | the web app asks the user API (tried) | stays Paseo's; nothing to share |
| `plugin/server/projects.ts`: adds projects with the browser closed | has no place | **our backend**, below |
| Account sign-in, Git accounts, disks, limits | user API | is there already; only screens are missing |
| Sign-in inside a sandbox (`signin.ts`, terminal) | T3 has its own screens for it | drop for T3 |

**Projects as a job of the platform.** `POST workspaces/{name}/projects` with `{name, kind, url?, branch?}` records the wish; a small helper in the sandbox makes the folder or clone and registers it at each running server, on the spot (`paseo`, `t3 project add`, both tried from inside). `GET workspaces/{name}/projects` gives state and a plain reason. Then both frontends show the same projects, and a job goes on after a restart by itself; today it waits until a browser is opened (ADR 0034).

Cost: M (API S, helper M, moving Paseo S). Paseo loses `plugin/server/projects.ts` (322 lines), patch 0014 (95) and `kaw-projects.json`, and "the plugin gets its connection from a call". The helper listens for the gateway only and gets no right it doesn't have: an agent in the sandbox can make folders anyway. **Built, without moving Paseo:** [ADR 0041](../adr/0041-projects-are-a-job-of-the-platform.md), [contract](projects-api.md).

### 3.6 One sandbox for both, or a kind per sandbox

Side by side: ports 6767 and 3773; worktrees in `~/.paseo` and `~/.t3/worktrees`; T3 keeps its checkpoints under `refs/t3/`; Claude's sessions lie in the same folder under different IDs. Memory of the container: Paseo alone 327 MiB, both 1.1 GiB just after the start with all agents on. T3's server itself used 290 to 520 MB. T3 with only Claude, idle: 386 MiB.

| | For | Against |
|---|---|---|
| **Both in every sandbox** | nothing to choose; a project is there in both; `Workspace`, API, disks, costs, limits unchanged; leaving T3 again deletes nothing | 0.3 to 0.7 GB per sandbox also for those who use one; two agents can edit the same files at once; threads are not shared and will look lost |
| **A kind per sandbox** | no extra memory; one place per thread | a field that never changes; every list, dialog and restore needs it; trying the other one means a new sandbox; the user must decide before knowing |

**Recommendation: both, in one container.** Two containers are out: locks don't hold between them, and Codex, OpenCode and others keep databases in the home that both would write. gVisor's hint to share a mount within the pod (`dev.gvisor.spec.mount.<name>.share: pod`) might bring the locks back; it is untried and nothing here relies on it.

**Which image.** A second one, `workspace-second-ui`: `FROM` the workspace image of the same build, plus `/opt/second-ui` (T3's binary without its web app, about 360 MB; policy, scripts). The published workspace image stays as it is, so nobody pays for it. A profile names it in `secondUIImage`; with the switch on its sandboxes start with that image at their next start. A profile without it has no second UI, and the list says so. The two are built and tested as a pair.

**Who runs it.** Paseo stays the container's main process. `image/entrypoint.sh` gets one line just before its last `exec`: if `/opt/second-ui/run` is there, start it in the background with `KAW_PATH`. There and not earlier, because by then the proxy and certificate variables are set and `litellm-setup.js` has written OpenCode's file. `run` prepares the settings, starts T3 with `setsid`, waits, and starts it again after 2 s, then 4, up to 60; after 5 good minutes from 2 again.

| What happens | Effect |
|---|---|
| T3 crashes | only its own agents end; Paseo and its answers go on (tried); T3 continues its threads after the restart, and stops doing so after three crashes in a row |
| T3 keeps crashing | a line in the pod's log each time, at most one start a minute; Paseo is not touched |
| T3 uses too much memory | `run` reads its server's own memory every 5 s and restarts it above 1.5 GB (tried with a stand-in). The agents aren't counted: they are the user's work |
| The pod reaches its limit | all of it ends, as today with any agent: under gVisor the sandbox is one process to the kernel (expected, not tried). A program that takes memory faster than in 5 s can do that. **This is the one thing one container can't prevent**, so the guard sits well below the limit |
| Paseo ends | the container ends and starts anew, with both |

- **Memory:** the profile's request 512 MiB higher with the switch on, the limit unchanged at 6 GiB; a profile below 4 GiB gets a warning in the README. No `NODE_OPTIONS`: every agent T3 starts would inherit it.
- **Health:** the pod's probe stays Paseo's, so T3 can't make a sandbox unready. The gateway sees for itself: until `/.well-known/t3/environment` holds an `environmentId`, the sandbox is "starting"; after a minute the list says that the second UI doesn't answer there, with Restart as the way out.
- **Logs:** to the container's, each line with `second-ui: ` in front, level warn; without the pairing code and QR code it prints at the start, which nobody can use anyway.

If memory hurts: start the server at the first connection (S), later.

### 3.7 Phone

Good, better than expected: `5-phone-list.png`, `6-phone-thread.png`, `7-phone-picker.png`. The store apps can't connect: they pair with each server directly and would need a way through the sign-in proxy. The web app can be put on the home screen.

### 3.8 Fork or patches

Four typical changes, made on v0.1.17 and carried to v0.1.18:

| Change | Result |
|---|---|
| Sidebar entry | clean |
| Heading "Environments" to "Sandboxes" (4 files) | clean |
| List of sandboxes and paths (5 files) | conflict, only an import line beside ours |
| One dialog for removing a project | real conflict: T3 had moved the code from a component into a hook. The new place is better, one hook for all callers |

The same edits as a **script that replaces exact text and stops unless it matches once** ran unchanged on both versions (the connection part, the one that conflicted as a patch). So:

- **No fork, no patch files.** `apply.mjs` with exact replacements, each with its spec line, plus our own package copied in. A missing match names itself; the type check and the browser test find the rest.
- **Keep touch points to about 20 single lines** that import from our package. Good seams: `layerPlatformConnectionSource` (sandboxes), `SidebarUtilityMenu` (entry), `useRemoveProjectMembers` (remove), the settings navigation list, the add-project part of `CommandPalette.tsx` (3,800 lines, the riskiest).
- **Follow releases every two to four weeks**, not weekly, plus security fixes. T3's servers and clients of different versions agree on what both can do, so sandboxes may lag behind. **Its database only moves forward**: a new image can't be rolled back on a used disk.

Build: 1 min 17 s on 3 CPUs; web app 162 MB without source maps.

### 3.9 Against the spec

Sizes: **S** a few files, one worker; **M** a feature with tests; **L** several features. "T3" = done by T3 itself, "both" = the backend serves both.

| Line | Second UI | Size |
|---|---|---|
| R1 to R7 | neutral; R1 and R3 then mean T3's look for T3. R7 nearly: account icon with initials in picker and list; the name repeats the sandbox's | S |
| P1 name, new sandbox, spinner | build; T3's add project wants an environment first | M |
| P2 several projects | T3 | – |
| P3 one remove dialog | build, one hook | S |
| P4 heading "Projects", plus | Paseo only. T3's list shows **threads** with the project above each, not projects with threads below | – |
| S1 sandbox without project | build with S2 | – |
| S2 one page, state, start, stop, enlarge, delete, restore | build | M |
| S3 projects and cost there | build with S2; projects known from T3's own data | S |
| S4 limits in plain words | backend done; show it | S |
| S5 kept disks | backend done; show it | S |
| A1, A2 add and sign in | backend done; screens | M |
| A3 account where the model is | T3 | – |
| A4 accounts in settings, "Manage accounts" | build: page, and the picker's "+" leads there | S |
| A5 any Git address | backend done; in P1's dialog | S |
| A6 Git accounts, search | backend done; screens | M |
| A7 honest selector | only the account's models through T3's settings (3.4); no-account case and "Provided" | S |
| A8 sign-in missing, in the chat | build | M |
| A9 counts within 10 s | with `live-accounts`: read the list every 2 s, T3 takes the change | in the slice |
| A10 all that a direct sign-in gives | both, the filter | – |
| U1 to U3 own setup | both, files in the sandbox; the page | S |
| M1, M2 | T3's picker: account, model, effort in one | – |
| M3 "Done" in Agent settings | Paseo only | – |
| V1 dictation | T3 has it; its model must be in the image or served by us | M |
| V2 voice mode | T3 dictates and reads answers aloud; a voice conversation was not found | L, or no |
| C1 costs | backend done; T3's Usage page would show others' prices, hide it | S |
| X1 | section 3.3 | M, in the slice |
| X2 | both: only stand-ins, tried | – |
| N1 no home server | gone by itself. `localhost` links and port list: hide | S |
| N2 | T3 has no such hint | – |

### 3.10 Name and icons

Counted in v0.1.18 without tests: "T3 Code" 213 times in 104 files of the web app, 2,425 in 11 translations, 6 in page and manifest, 200 in shared packages, 399 in the server; "T3 Connect" 158 times in the web app; wordmark or app icon used in 8 files; 7 icon files; addresses of `t3.codes` in 4 files.

- **Web app:** replace the text in the finished build, one step for all (tried), and fail the build if `T3 (Code|Connect|Chat|Tools)`, `t3.codes` or the wordmark is left in what it shows. Icons, manifest and the two logo components are our own files. T3 Connect, "Wrapped", mobile and download links are removed, not renamed.
- **Sandbox:** the server is the unchanged binary and names itself to agents and vendors ("T3 Code" in Codex's user agent, `t3-code` for Claude). That is factual, not our branding. The image is called `…/workspace-second-ui`, without T3 in the name.
- **The name is one build argument**, `APP_NAME`, which the step above puts in. The chart value `secondUI.name` is what the gateway's own pages and the link in Paseo say. The published image has one name, so another one means another build; CI compares the two defaults.
- **The key is `secondUI`** in chart, config and Go, `second-ui` in paths and images, `/opt/second-ui` in the sandbox. It says what it is, is nobody's brand, and stays right whatever name users see. ("Threads" is another company's product, so it is out as a name too.)
- **One line in About:** "Based on the T3 Code source code (MIT). Unofficial, not affiliated with T3 Tools, Inc." with their licence and the third-party notices, which stay in the image. Today's README may name T3 the same way.

I read the policy as a reader, not as a lawyer.

## 4. Design

```
                              ┌─ today's host ──→ home server ───────────────→ sandbox N :6767
browser ─ sign-in proxy ─ gateway ─ UI's host ─┬→ web app (static, one for all users)
                              │                └→ /.kaw/api/v1, the user API
                              └─ boxes' host ──→ /N/… ────────────────────────→ sandbox N :3773
```

| Part | Where | What |
|---|---|---|
| Web app | `second-ui/web/` | `UPSTREAM` (tag, commit), `apply.mjs`, `package/` (our code), icons, `Dockerfile` with `APP_NAME` |
| Sandbox | `second-ui/box/` | `Dockerfile` (`FROM` the workspace image, release archive by checksum), `policy.json`, `run`, `setup.js` |
| Hook | `image/entrypoint.sh` | one line |
| Gateway | `internal/gateway/secondui.go` | which host serves what, box route, sessions, header lists, policies, CORS |
| Pod | `internal/render/sandbox.go` | image of the profile, network label, port |
| Chart | `secondUI: {enabled: false, name, host, boxesHost, web: {image}}`; `config.profiles.*.secondUIImage` | web Deployment and Service, no ServiceAccount token, read-only; network `boxes` |
| CI | `.github/workflows/second-ui.yaml` | own path filter; nothing in `paseo.yaml` changes |

With the switch off, the rendered chart and pods are the same as before.

## 5. The thin slice

For Sonnet workers. Decisions are made above; `work/` holds working stand-ins (`gw.js` for the gateway's rules, `patch/` for the web app, `settings.js`, `start.sh` and `second.sh` for the sandbox, `etc/policy.json`, `x5.py` and `x6.py` with `rogue.js` for the test, `auth/` for Authelia and Caddy). They are trial code: take the behaviour, not the text.

**Can be built now** (new folders and files, no conflict with `live-accounts`)

1. **Web app** (`second-ui/web`, own workflow). `VITE_HOSTED_APP_CHANNEL=latest`, `T3CODE_WEB_SOURCEMAP=0`; the 7 edits; `environments.ts`, `credentials.ts`; name and icons, and the check that no "T3" is left; T3's pages for sharing, devices, browser, Connect and "Wrapped" out of the menus; one entry "Sandboxes" in the sidebar's bottom row, a dialog with name, state, reason, Start and Stop. Done when a browser test drives it against stand-ins, on a computer and a phone.
2. **Sandbox image** (`second-ui/box`). `run` as in 3.6: `--mode web --host 0.0.0.0 --port 3773 --bootstrap-fd 3`, `environment-id` from `PASEO_SERVER_ID` before the first start, `T3CODE_ENVIRONMENT_LABEL`. `setup.js` against a sample `accounts.json` in the form of ADR 0038. Done when the image's test shows: both servers answer; crash, guard and end as in the table; each instance offers exactly its account's models; a changed list counts within 10 s; Claude, Codex, OpenCode and omp pass the filter; `no-avx2-emulated.sh` with the binary; also under `runsc`, as in the trial.
3. **Gateway** (`internal/gateway/secondui.go`, and the safety test with the real handler). It touches `gateway.go` at one place, the choice by host, and nothing `live-accounts` changes. Session scopes: `orchestration:read orchestration:operate settings:write preview:operate diagnostics:read terminal:read terminal:operate source-control:write filesystem:read filesystem:write`. Done when all three parts of the safety test pass, their controls fail, and Paseo's gateway tests are unchanged.
4. **The missing check** in `test/e1-isolation.sh`: sandbox to gateway is shut. Useful today, without T3.

**Needs `live-accounts` on main** (it changes `sandbox.go`, `entrypoint.sh`, `config.go`)

5. The hook in `entrypoint.sh`, the profile's image, label, port and config, the chart. Test: with the switch off nothing differs.
6. The rest of the checks for `e1-isolation.sh`, the README part for the administrator, and the try on the cluster.

**Done when**

- On the cluster, signed in, a user opens the second UI, sees their sandboxes with state, starts one, opens a project, chats with Claude through their account, sees only that account's models, and the cost counted for it; the same on a phone.
- An account added meanwhile can be used within 10 s, without a restart.
- Another user gets 404 for that sandbox, by path and WebSocket.
- The safety test and `e1-isolation.sh` pass; `test/no-avx2.sh` has run on the node without AVX2.
- With the switch off, chart and pods are as before, and Paseo's tests are green.

**Not in it:** New project, accounts pages, Git accounts, remove dialog, disks, costs page, voice. Projects are added with T3's own "Add project" in a running sandbox.

## 6. Then, in order

| Step | What | Size | Also helps Paseo | State |
|---|---|---|---|---|
| 1 | Thin slice | L | – | done |
| 2 | Projects as a job of the platform (3.5) | M | yes: less code, survives restarts | done for this interface (ADR 0041) |
| 3 | Shared rules | S | same behaviour in both | done |
| 4 | New project and the Sandboxes page (P1, S1 to S5, C1, A5) | L | – | done |
| 5 | One remove dialog (P3) | S | – | done |
| 6 | Accounts (A1, A2, A4, A7, U) | M | – | done, but for own setup (U) |
| 7 | The chat's sentence and button when a sign-in is missing (A8) | S | the wording | open |
| 8 | Git accounts (A6) | M | – | done |
| 9 | Dictation (V1) | M | perhaps the same speech service | open |

**Shared rules:** not a package of their own. `client/api.ts`, `client/model.ts`, `client/account/model.ts`, `client/account/vendors.ts`, `client/signin/signin.ts` and `shared/project-rules.ts` stay in `plugin/`, with their tests; the web app's build takes them as a second build context. The screens can't be shared: Paseo's are React Native, T3's are web components with Tailwind.

## 7. What each later wish costs with two frontends

| Kind of wish | Example | Cost against one frontend |
|---|---|---|
| Backend only | keep disks 30 days | the same, plus one more look |
| Rule or text | a clearer sentence for a limit | the same with the shared package, twice the pictures |
| Screen or dialog | sort sandboxes by cost | close to twice: two screens, two browser tests, two approvals |
| Change to the frontend's own control | the model selector | often wanted in one only; each has its own answer |
| Upgrade of the frontend | – | a second one, and this one moves faster |

These are judgements from the sizes above, not measurements. Rule to keep it bearable: a wish names the frontend it is for; "both" is a decision, not the default.

## 8. Risks

- **Pace.** 6,487 files changed in one release. A big rewrite of its web app could cost us a step's worth of work. Exit: switch off, sandboxes and projects stay.
- **Closed door.** T3 takes no contributions for connection methods and promises no stable interface; our seams can vanish.
- **One host for all sandboxes of a user.** If the rules of 3.3 fail, a hostile sandbox reaches the user's others, and can sign them out by overwriting the sign-in cookie. The test with a hostile server must never be skipped.
- **One container.** A second UI that takes memory faster than its guard looks ends the sandbox, Paseo included. And what both servers' agents keep in the home, they share.
- **More to set up.** Two names and an Authelia rule; with the rule missing the app stays empty, so it has to say why.
- **No way back** for a disk's T3 database after an upgrade. Threads would be lost, not files.
- **Two agents, one working folder.** Possible today with two Paseo agents too, but less visible across two apps.
- **Resuming.** Both servers continue interrupted agents after a restart. T3 stops after three crashes, ours in Paseo within an hour; each counts only its own.
- **Trademark.** T3 says it enforces its rights. The build check in 3.10 is there so that nothing slips through at an upgrade.

## 9. Questions only the owner can answer

1. **What is it called, and under which addresses?** It needs a name and an icon of its own, and two addresses: one for the app, one for its sandboxes. *Recommendation:* a plain word that is nobody's product, checked before it is published, and for the addresses `<name>.` and `boxes.` beside today's.
2. **Both frontends in every sandbox, for 0.3 to 0.7 GB each?** *Recommendation:* yes (3.6).
3. **May pages an agent draws run their scripts, shut in and without network?** T3's charts are partly drawn by scripts. X1 says nothing from a sandbox runs in the browser. *Recommendation:* no for now, static as in Paseo. If wanted later: another host name for them, and a new line in the spec.
4. **Is it to replace Paseo one day, or do both stay?** It decides whether steps 4 to 9 are worth it. *Recommendation:* use the slice for two weeks, then decide; do step 2 in any case.
5. **T3 lists threads, newest first, with the project above each, not projects with threads below** (`1-app.png`). Is that what you liked? *Recommendation:* leave it as T3 has it (R1).
6. **How often do we take a new T3?** *Recommendation:* every two to four weeks and for security fixes.
7. **Is voice mode (V2) needed here?** *Recommendation:* no, dictation only.

## 10. Pictures

`1-app.png` projects and threads of two sandboxes; `2-picker.png` accounts in the model choice (before the fix, with models the account lacks); `9-models.png` the same with only the account's models; `3-providers.png` accounts as providers; `4-environments.png` sandboxes as T3 shows them; `5-phone-list.png`, `6-phone-thread.png`, `7-phone-picker.png`, `8-phone-providers.png`. For the safety part: `x1-chat-front.png`, `x1-render-front.png`, `x4-*.png`, `x3-term.png`; `x1-*-front0.png` are the control without our policy.
