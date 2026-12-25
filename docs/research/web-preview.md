# Web previews from sandboxes: design

> Decided on 2026-12-24: the domain is a setting. A subdomain per app to start with, a separate domain when wanted. Where this text insists on a separate domain, that is a recommendation. On a shared parent domain the gateway removes the sign-in cookies before the app; requests to sibling services with the user's cookie stay possible.

I read the source and the web docs. Nothing was run. Points marked **[test]** are unproven.

## Verdict

Build the owner's plugin, with two corrections.

1. **It runs only on the home server, not in the sandboxes.** Every Paseo daemon since 0.17.6 already has a TCP tunnel over its normal port 6767. The plugin uses that to reach `127.0.0.1:<port>` inside the sandbox. This needs no code in the sandbox and no new port or network rule towards it.
2. **A plugin can't provide the isolation.** The gateway serves each sandbox and port on its own origin, under a **separate domain**, on a **separate listener**.

```
browser --https--> 5173-<hash>.preview-domain --> gateway :8082 (ticket cookie, no identity headers, no API)
   --> home server :6768 (new preview plugin, server half)
   --> sandbox :6767 (Paseo's own network tunnel) --> 127.0.0.1:5173 or [::1]:5173
```

## Options

### A. A plugin half in the sandbox carrying HTTP: no
- Plugins have RPC and subscriptions, but no HTTP routes. Binary works, up to about 100 MiB per value.
- A home-server plugin can't call a sandbox plugin. `hosts.client(id)` returns a `PaseoApi` (`client/src/index.ts:697`) with hosts, terminals, workspaces, projects, agents, providers and config. It has no plugin RPC and no tunnel.
- Patch 0001 stops the browser from using a sandbox plugin's client half.
- With the browser as the other end, only a service worker or `srcdoc` could show the page. A service worker would sit on the web app's origin, which is forbidden. `srcdoc` breaks real apps (see Isolation).

### B. Gateway straight to the sandbox port: no
- Dev servers usually listen on loopback only.
- Plan rule 3 lets only the home server reach a sandbox, and the home egress policy allows only 6767.
- It would give the internet-facing gateway a path to every sandbox.
- Its good part, one host name per port, is kept.

### C. What Paseo has

| Piece | State | Use |
| --- | --- | --- |
| Service proxy | removed in 0.19, config ignored (`server/src/server/config.ts:386`) | none |
| Network tunnel | on, not switched off by us; multiplexed, flow control, 256 streams | **yes, for the last hop** |
| Browser tab | Electron only; on the web it says "unavailable" (`app/src/desktop/browser/pane/index.web.tsx`) | place for the preview tab in v2 |
| Tunnel providers (Cloudflare, Tailscale) | on, none installed; they give a *public* URL, and the sandbox can't reach their services | hook for other Paseo hosts |
| Relay | off on purpose (plan rule 6) | carries Paseo clients, not web pages |

Patch 0001 blocks only client code of sandbox plugins, none of the above. The tunnel's client lives in the desktop package (`tunnel-mux.ts`, 603 lines) and I found no copy in the server packages. We write a smaller one.

## Isolation

**What isolates it:** origin `https://<port>-<first 16 hex of sha256(workspace UID)>.<previewDomain>`.
- `previewDomain` must be a different registrable domain from `publicHost`, e.g. `agents.example.com` and `*.example-preview.net`. The gateway checks this with `golang.org/x/net/publicsuffix` and refuses to start otherwise.
- Paseo's `serverID` can't be the label: it is base64url, so case-sensitive (`internal/names/names.go:161`).
- The UID means a recreated sandbox never inherits old storage or service workers.

**Why not a subdomain:** Authelia's cookie domain is typically the parent domain, so the browser would send `authelia_session` to previews too. HttpOnly doesn't help against the rest:
- A preview could set `Domain=example.com` cookies, disturbing `kaw_csrf` and the sign-in session.
- It would be same-site with every other app there, so SameSite cookies would be sent.
- No response header prevents this.

**Why not an opaque origin** (`sandbox` without `allow-same-origin`):
- `localStorage`, IndexedDB and `document.cookie` throw; service workers don't work.
- Module scripts and fetches run with `Origin: null`, which dev servers reject. Workers from a URL fail.
- HMR sends `Origin: null`.
- Under a path prefix, absolute paths and redirects break too.

**Rules on the preview listener** (new handler; it must not pass through `ServeHTTP` or `modifyResponse`)
- It never reads `Remote-User` and has no `/.kaw/api`. A client could forge that header on this route, so it gets its own Service port.
- `forbiddenUpstream` (`gateway.go:265`) drops all cookies, but apps need theirs. Strip only our cookie, the configured sign-in cookie names, and all `Remote-*` headers.
- Remove `Domain` from the app's `Set-Cookie`; refuse names starting with `__Host-kaw`.
- Previews are same-site with each other, so sandbox A's page could send requests to B's. Allow only:
  - `Sec-Fetch-Site: same-origin` or `none`
  - top-level GET navigations
  - WebSockets whose `Origin` equals the host
- Cost of that rule: a frontend on 5173 can't call an API on 8000 directly. It must use the dev server's proxy.
- `setPolicy` and `askWhole` (`policy.go:59`, `:82`) are not used: script hashes, a 1 MiB page limit and dropped `Range` would break apps and downloads.
- Add our own CSP: own origin, inline, eval, `data:` and `blob:` only, plus an administrator's list `preview.allowedSources`. Without it a preview could send data out past iron-proxy, or probe the user's home network.
- **Remaining hole:** a page in its own tab can navigate itself to `evil.com/?data`. No header stops that. ADR 0025's promise is weaker for previews, and the new ADR must say so.

**Only that sandbox's localhost:** Paseo's tunnel would dial any address except metadata and link-local ones (`network-tunnel/internal/destination-policy.ts:190`). So the plugin hard-codes `127.0.0.1`, then `::1`, and refuses 6767. The browser can choose only the port. Even a hostile sandbox gains nothing beyond the network it already has.

## Access and expiry

1. The stable link is `https://<publicHost>/.kaw/preview/<serverID>/<port>?to=/path`. It holds no secret. Someone else opening it gets "not found".
2. The gateway checks sign-in, group and ownership. It redirects with an HMAC ticket valid for 30 seconds and bound to that label.
3. `/.kaw/enter` on the preview origin swaps it for a `__Host-kaw_preview` cookie: HttpOnly, Secure, 8 hours, one sandbox and port. It is never forwarded.
4. After expiry, a page load leads back to the stable link; other requests get 401.
5. If that link is opened from another site, it shows one "Open" button first. Otherwise a page could trigger GETs in another of the user's sandboxes.

Stopping or deleting the sandbox ends the preview. Someone removed from the group keeps access for up to 8 hours. The key is random at start, so a restart only means reopening; more than one replica needs a shared secret.

## What the user sees

- **v1:** clicking `http://localhost:5173` in the terminal, chat or Scripts menu opens the preview in a new browser tab, also on a phone. The Sandboxes screen gets "Open a port". If nothing is listening, a page says so and retries.
- **v2:** a preview tab beside the chat.
  - It goes into Paseo's web `BrowserPane` by patch. A home-server plugin's panels stay scoped to its own host, not sandbox workspaces (`plugin/client/open.ts` hit the same limit).
  - It needs `frame-src` in `policy.go:50` and a `Partitioned` cookie. Sources conflict on iOS Safari support, so phones keep the new tab.
- **v2:** "Port 5173 is open", with a button.

**Detecting ports:** v1 needs none, because dev servers print their address. For v2, the plugin probes about 12 common ports through the tunnel while the workspace is open. Reading `/proc/net/tcp` and `tcp6` finds any port and works in current gVisor source, but it needs code in the sandbox. **[test]** in your own build.

**Dev servers**
- Send `Host: localhost:<port>`, and rewrite `Origin` the same way once it is checked. That satisfies Vite's `allowedHosts`, Next's `allowedDevOrigins` and Django without configuration.
- Rewrite `Location` back, and pass the real name in `X-Forwarded-Host` and `X-Forwarded-Proto`.
- HMR uses the page's own host, so it should work over `wss` **[test]**.
- Still broken: absolute URLs built from `Host`, calls hard-coded to `localhost:8000`, and OAuth callbacks.

**Large downloads:** streamed both ways, `Range` kept. The tunnel window is 512 KiB per stream and 4 MiB per connection. Our client must return credit only after the browser has read the data, and ping, since Paseo closes a tunnel that is silent for 45 seconds.

## Immediate fix: the wrong localhost link

`buildLocalServiceUrl` (`packages/app/src/utils/workspace-script-links.ts:21`) returns `http://localhost:<port>` for every connection that isn't `directTcp`, including `routed`.

New patch `0005`, about 15 lines plus tests:
- In the web app, return no link for `routed` connections.
- In the terminal (`terminal-pane.tsx:1247`) and chat (`use-file-link.ts:466`), show "This address is inside the sandbox" instead of opening it.
- Leave Electron alone: there the link works through its own tunnel.

## Changes (estimated lines)

| File | Change | Size |
| --- | --- | --- |
| `internal/gateway/preview.go` (new) | listener, ticket, cookie, request rules, headers, CSP, error pages | 300 + 350 tests |
| `internal/gateway/gateway.go:205` | branch for `/.kaw/preview/`, which is a 404 today | 15 |
| `internal/gateway/run.go`, `cmd/kube-agent-workspaces/main.go`, `internal/config/config.go:83` | second server, settings, domain check | 60 |
| `preview-plugin/` (new, separate plugin) | `server/tunnel.ts`: hello, ticket, frames, flow control (300); `server/proxy.ts`: HTTP and WebSocket on 6768 (150) | 450 + 250 tests |
| `plugin/Dockerfile`, `internal/render/homeplugin.js:13` | ship and list two plugins, not one | 25 |
| `internal/render/home.go:113`, `:158` | port 6768 on Service and container | 5 |
| Chart: `networkpolicy.yaml` (`home-ingress`), `gateway.yaml`, `values.yaml` | 6768 from gateway to home, 8082, settings | 50 |
| `patches/paseo/0005` | v1: loopback links lead to `/.kaw/preview/…` | 60 + tests |
| `plugin/client/` | "Open a port" | 40 |
| ADR 0027, chart README, tech tree | | 100 |

**Other Paseo hosts:** the same package can run on any daemon, dialling localhost directly and registering as a tunnel provider. Paseo's Scripts → Tunnel menu then shows its URL. That needs its own access control, so leave it for later but keep the tunnel and proxy code free of `kaw` names.

## What the administrator sets up

1. A second domain with wildcard DNS `*.example-preview.net`.
2. A wildcard certificate (DNS-01 challenge).
3. A route for it to gateway port 8082, **without** Authelia, with WebSockets and no short timeouts.
4. `gateway.preview.domain`, plus the sign-in cookie name if it isn't `authelia_session`.

Without these, previews stay off and the link explains why.

## Tests

- **First, before building:** a throwaway tunnel client from a home pod to a dev server on `127.0.0.1` and one on `::1` in gVisor. Also confirm that a passwordless sandbox daemon issues the ticket, as `hostsync.js` already connects that way.
- **Gateway:** forged `Remote-User`, wrong label, expired or altered ticket, another user's sandbox, cookie stripping, sibling-origin requests and WebSockets, same-site domain refused at start.
- **Plugin:** port 6767 refused, no target other than loopback, 1 GB download with a slow reader at stable memory, half-closed connections, sandbox restart.
- **Browser:** extend `test/browser-safety.sh` with a hostile preview that tries the user API, cookies, framing, outside requests and a sibling preview.
- **Real apps:** Vite and Next.js with HMR, Flask or Django, a service worker, a phone.

## Risks

- The tunnel protocol is internal to Paseo. The version is pinned; add a check like `test/mermaid-hash.sh`.
- Previews can leak data by navigation (above).
- A preview can imitate a sign-in page. Its address shows the other domain.
- Heavy traffic shares the home server's memory limit.
- The strict CSP blocks CDN fonts and maps until they are allowed.

## Order

1. The localhost link fix.
2. The tunnel spike.
3. **Smallest useful version:** own origin, tickets, HTTP and WebSocket, clickable links in a new tab.
4. Port detection and the preview tab.
5. The tunnel provider for other Paseo hosts.

**For the owner to decide**
- Is a second domain acceptable? Without one I would not ship this.
- Is the strict CSP the right default? I recommend yes.

