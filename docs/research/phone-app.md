# Paseo's official apps, paired with the platform

Can the official phone and desktop app reach a user's home server and sandboxes, signed in by pairing the device? Trial and design. Nothing here is built.

Tried on 1 Jan 2027 with throwaway servers and a stand-in model:

- **Home server:** our image `paseo:0.22.4-fde0368`, set up as `internal/render/home.go` does, and Paseo's own image 0.23.3 with our plugin and host sync added.
- **Sandbox:** `workspace-second-ui:db04ab6` (Paseo 0.22.2), once Paseo's own 0.23.3.
- **Client:** the unpatched web app of 0.23.3 in Chromium, at computer and phone size, and the official CLI, through `relay.paseo.sh` and through a relay of our own.

**No real phone, no native app and no cluster was used.** The native apps are built from the same source, but what is said about them is read, not seen. "Source" below marks what was only read.

## 1. In short

- **It works, but not with the home server we run.** Device credentials came with Paseo 0.23.0 (28 Dec 2026). Our image has 0.22.4, where `paseo access` doesn't exist. With the relay on, whoever has the pairing link is the owner, and no device can be revoked. So moving the fork and our patches to 0.23 comes first.
- With 0.23.3: an invitation pairs a device, a client without one is refused on the relay, direct connections stay as they are, and revoking cuts a device off within about a second. Chats, questions, diffs, terminals and our accounts work.
- **The largest loss is X1.** The official app asks whether to run a plugin that a sandbox offers. One tap on "Allow" and it runs in the app and can read the device's key. The home server can prevent that, with a small patch.
- **Recommendation:** no outside relay. A small relay beside each home server, which the gateway reaches under a second host name that doesn't pass Authelia. In the trial it took 28 lines and no change to Paseo. Pairing, the list of devices and signing out are Paseo's own page.
- Sandboxes, accounts and New project stay in the web app, and there are no notifications while the app is closed.

## 2. What the trial showed

| Question | Answer |
|---|---|
| Our image 0.22.4, relay on | The plain pairing link made a client the owner, in the app and the CLI. `paseo access`: unknown command |
| Pairing with an invitation (0.23.3) | Works in the app and the CLI. The app shows host, key and relay, and asks once |
| Without an invitation | Refused: "Invite required. Only invited accounts can use this host" |
| Direct connections meanwhile | Unchanged, no sign-in |
| Revoking, with a terminal open | The app said "Reconnecting" in the second after the command and didn't come back. What ran in the terminal goes on in the sandbox |
| Projects and chats of a sandbox | Shown, through the one pairing with the home server |
| Chat, question, diff, terminal | All worked at phone size, the output of the terminal checked at computer size only |
| Accounts | The entries `kaw-...` are in the model picker as "Claude · Claude", among the plain agents, which have no sign-in there. They have no icon of their agent |
| The home server as a place to work | Offered: in New workspace, Add project and the list of hosts, under its pod's name. Our plugin refused `workspace create` from the CLI with its sentence (ADR 0023) |
| Our plugin | The app asks whether to run it. Refused: everything else works. Allowed: the icon "Sandboxes" appears, and its page says "Your sign-in has ended. Reload the page to sign in again", since it calls the gateway on the app's own origin |
| Restart of the home server | Pairings stay |
| Update 0.22.4 to 0.23.3, same disk | Server key, pairing link and hosts stay. **The relay is open until invitations are required once** |
| Back to 0.22.4 | **The relay is open again**, to everybody who ever had the link, revoked devices included. Forward again: closed, and the pairings work |

### Versions

| Client | Home server | Sandbox | |
|---|---|---|---|
| 0.23.3 | 0.22.4 | 0.22.2 | works, without device credentials |
| 0.23.3 | 0.23.3 | 0.22.2 | works |
| 0.22.4 | 0.23.3, invitations required | | refused, also with an invitation |

The stores update the app by themselves, so the home server has to follow Paseo more closely than today.

### Notifications (source)

They exist only in the native apps. The app gives its push token to **every** host it is connected to, sandboxes included, and each host posts to `exp.host` (Expo), which passes it on to Apple or Google. The text isn't encrypted for Expo: title, and by default a preview such as the command an agent asks about. "Hide notification previews" makes the host leave that out, but 0.22.2 in our sandboxes doesn't know the setting.

Here nothing would arrive: the home server has no internet and the sandboxes' proxy doesn't allow `exp.host`. Allowing it is a bad trade, because an agent could send any text there to a token of its own. A sandbox also keeps the token when the device is revoked at the home server.

## 3. Safety, by weight

1. **Plugins of sandboxes (0001, X1).** A plugin installed in the sandbox was offered with the same dialog as ours ("Handy tools", host "demo"). After "Allow" it ran and saw the app's storage, with the device's key for the home server in it. Paseo says itself that a plugin reaches the user's other connected hosts: on a real phone perhaps their own computer. The key is in the app's ordinary storage in the native app too, not in the phone's key store (source).
   - The role `collaborator` is **no** protection. A sandbox with 0.22.2 refused to hand its plugins to it, one with 0.23.3 offered them, and the sandbox decides.
   - What helps is the home server: all traffic to sandboxes passes through it in the clear. If it refuses requests `plugin.*` to sandboxes, the app never learns of their plugins. That a refused request leads to no question was seen with 0.22.2. The patch itself isn't tried.
2. **A pairing outlives the sign-in.** This way never meets Authelia or the gateway's check of groups. A disabled user, or one who left the group, keeps their paired devices until somebody revokes them. Section 5 limits this.
3. **Going back to an older version opens the relay** (section 2). The relay must refuse to run unless the home server requires invitations.
4. **No Content-Security-Policy (ADR 0025).** A Markdown file with an outside picture loaded it from the user's device. So an agent can send out what it knows, past its proxy, when the user looks at a file. `app.paseo.sh` sends no policy either. **We can't prevent this in an official app.**
5. **Links to `localhost` (0006)** open on the user's own device.
6. **Clipboard and icons (0004).** The official app loads xterm's clipboard add-on without the limit our fork has, so terminal output can ask for the clipboard in the web and desktop app, as far as the browser allows it (source, not tried). Icons from sandboxes are drawn as well (not tried).
7. **Work on the home server (0003):** only the plugin's refusal holds.

What a device may do:

| | `owner` | `collaborator` |
|---|---|---|
| Chats, files, terminals, projects in all sandboxes | yes | yes |
| Invite and revoke devices, change the relay and hosts, restart, manage plugins | yes | refused (inviting and adding a host tried) |

`collaborator` is enough and better: a stolen phone then can't add further devices. But Paseo's button "Connect another device" adds a device to the *owner*. "Invite someone" makes a collaborator.

The desktop app pairs in the same way. Its browser tabs can also reach ports of a sandbox through the home server. That needs `workspace.write`, which a collaborator has, and gives no more than a terminal there does (source).

- **The relay and who runs it** see the home server's ID, addresses of both sides, times and sizes. Not the content, nor the key or the invitation (Noise NK, source). They can cut connections. On the official relay anybody who knows the ID can also take the server's place, which only breaks the connection.
- **A stolen QR code** works once and for 10 minutes, and the owner then sees one device too many. A used or expired one has no value.
- **A stolen, unlocked phone** can do all a collaborator can, which includes running commands in every sandbox, until it is signed out on the Devices page.

## 4. Ways without the official relay

| | (a) `paseo-relay` in the chart | (b) relay beside the home server | (c) no relay, a host name for devices | (d) VPN |
|---|---|---|---|---|
| Public, without Authelia | the relay, for both sides | one path on a second host name; only clients, only known IDs | the home server's own sign-in, in reach of everybody | nothing |
| An unknown visitor reaches | a pipe; without the server's key no handshake | the same | Paseo's server before sign-in | nothing |
| New network rules | home servers out to the relay | gateway to one more port | none | the VPN to every home server |
| Encrypted from device to home server | yes | yes | only up to Traefik | by the VPN |
| Changes | chart: one more service in Elixir | a script of about 80 lines, a route in the gateway | a host name per user, since the app takes only host and port; access control for browsers too | per user and device; a VPN app on the phone |
| Browsers | unchanged | unchanged | must be let in by our plugin; if it fails, nobody gets in | unchanged, and the daemon takes every VPN client for the owner unless access control is on |
| Effort | M | M | L | S for one user, L for several |

- **The gateway sees (b), not (a).** With (b) every connection of a device passes the gateway with the home server's ID, so the gateway can limit and end it. That is the only place where a user's sign-in can count for a device.
- **(a)** Apache-2.0, like Paseo and its `packages/relay`. Made for thousands of servers: clusters, moving sessions, 40 settings. Its repository says it is under active development. Servers with IDs like ours (`srv_...`) need no credential at it.
- **(b)** The protocol is small: one control connection per server that is told about each client, and one connection per client whose frames are copied. `cloudflare-adapter.ts` has 648 lines, many of them for Cloudflare and old versions. The encryption is between app and server and doesn't concern the relay. **Tried:** 28 lines of Node beside the home server, with the official client paired through it and working. Not tried: TLS, Traefik and the native app.
  - *In the gateway* instead: the same protocol in Go, but home servers would need a way out to the gateway, and both sides have to meet in the same replica.
  - *Inside Paseo's server* ("integrated"): possible as a patch. But then the same port serves devices and browsers, and a mistake makes a stranger the owner. Beside it, whatever comes through the relay's port counts as relay and needs a device credential. It could be proposed to Paseo later.
- **(c)** In 0.23 a plugin can judge connections by their headers (`registerAccessAuthenticator`). In the trial it saw a header added by a proxy, so the gateway could mark browsers. Not tried to the end. Paseo's HTTP addresses don't take device credentials, and host sync would have to change too.
- **(d)** Tailscale's client and Headscale are BSD-3-Clause; Tailscale's own control service is a product. Good for a single user with a VPN already, no answer for the platform.

## 5. Recommendation

(b): **a relay beside each home server, no outside relay, also not as a first step.** Pairings contain the relay's address, so starting with the official one means pairing every device again later, and giving home servers internet access until then.

```
phone ── wss://phone.example.org/ws ── Traefik (no Authelia) ── gateway ── home server's pod: relay :8787 ── Paseo
browser ── https://paseo.example.org ── Traefik + Authelia ──── gateway ── home server's pod: Paseo :6767
```

Parts:

1. **Relay** (`internal/render/relay.js`): a container in the home server's pod with the same image, like host sync. Paseo connects to it on localhost (`PASEO_RELAY_ENDPOINT`), and pairing links name the public host (`PASEO_RELAY_PUBLIC_ENDPOINT`). Set by environment, neither can be changed in the app. Before it opens its port, it makes the home server require invitations (`paseo access require-relay-invites`, which can't be undone) and checks that it does. On a Paseo without that command it stays shut, which covers going back to an older version.
2. **Gateway:** on the second host name only `GET /ws` with `role=client`, `v=2` and the ID of a known user's home server, sent to port 8787 and never to 6767. Everything else is 404. Limits for connections per address and per user.
   - **A device works only while its user has signed in on the web in the last 30 days.** The gateway keeps the time of the last admitted web request, refuses devices after that and closes their connections. So the devices of a disabled user stop by themselves. It needs a place for that time, such as an annotation on the `User` written once a day, and for that the right to patch users, which it doesn't have today.
   - Not in our plugin, although Paseo's hook `access.admit.before` can do it (tried with 40 seconds: refused before a sign-in, admitted after it, refused once it had run out): the user is the owner of their home server and can switch plugins off.
3. **Paseo patch:** the home server refuses requests `plugin.*` to sandboxes, for every client, and offers its own plugin to no device that comes through the relay. Then the official app never asks about a plugin of ours, and the user's rule is simple: a question about a plugin is always to be refused.
4. **Our plugin**, with the same hook: a connection through the relay never has more rights than `collaborator`, so Paseo's button "Connect another device" is safe to use as it is. That it can narrow an owner's device is from Paseo's documents. It protects the user from their own stolen phone, and is gone if they switch the plugin off.

**The user, once per device:** open the web app, Settings, the home server, Devices, "Connect another device"; scan the QR code with the Paseo app (valid once, for 10 minutes); "Connect". The same page lists the devices with the time of their last use, each with "Sign out".

**The administrator, once:** a second host name with a certificate, its route in Traefik **without** Authelia and with a rate limit, and `phone.host` in the chart's values. Empty means off, which is the default. Optionally the number of days.

**What stays impossible in the official app:** creating, starting, stopping or deleting sandboxes; accounts and Git access; our New project (Paseo's own can add a folder to a running sandbox); "This sandbox is stopped" with Start, it says "Reconnecting"; protection from outside pictures; notifications while it is closed.

### Or the web app on the home screen?

It has all of the above and stays behind Authelia and the Content-Security-Policy, and the page already has what a home-screen icon needs. It lacks web push: 0.23.3 has no service worker. Web push would have to be built in the fork, with a sender in the platform. Its content is encrypted up to the browser, unlike Expo's.

So: **for managing sandboxes and for notifications the web app serves better, for reading and answering in a native app the official one.** If notifications are the reason for wanting the app, web push should come first.

## 6. Steps

| | Step | Size |
|---|---|---|
| 1 | Fork and our patches to Paseo 0.23.x, home image from it. Needed anyway; 0.23 has accounts of its own, which overlap with ours (0013, 0034) | L |
| 2 | Patch: no `plugin.*` to sandboxes, no plugins to devices, with a test that a hostile plugin is never offered to an official client | S |
| 3 | `relay.js` with its check, in the home server's pod; port and network rule | M |
| 4 | Gateway: second host name, limits, the 30 days, tests for everything it must refuse; chart values and README | M |
| 5 | Plugin: no more than a collaborator's rights for devices | S |
| 6 | The Devices page in our app: our patches must leave it in place, and the home server needs a readable name instead of its pod's. Its switches "Access control" and "Host password" would lock out browsers and host sync, so the plugin has to refuse both (`access.policy.before`). This comes with 0.23, phones or not | S |
| 7 | Trial on the cluster with a real iPhone or Android phone and the desktop app, including revoking and a disabled user | S |
| 8 | An ADR, which also changes 0004 and 0019 (the relay is off, one host name) | S |

## 7. Questions for the owner

1. Is the official app still worth it without notifications, New project and sandboxes, and with outside pictures loading? Or should web push for the web app come first? Recommended: step 1 and 2 in any case, then web push if notifications matter more.
2. May a paired device go on for **30 days** after the last sign-in on the web? Shorter is safer and means signing in more often.

## 8. New project in the unmodified app

Tried on 1 Jan 2027 with the web app of 0.23.3 at phone size against stand-ins; stopped before a real phone, as [0047](../adr/0047-one-paseo-server-with-its-own-sign-in.md) changes who asks the platform. The relay above is set aside with it.

| Way | What happens |
|---|---|
| **A. A page of our plugin** | Works: "New project" in the sidebar, name or Git address, and the app opens the project when it is ready. A new sandbox appears in the list by itself. Needs "Allow plugin" once on the phone |
| **B. The server answers Paseo's own Add project** (More, Add project, Clone or New folder) with a refusal | Works without a plugin: "“garden” is being set up in a sandbox of its own. Close this: it appears in the list by itself." It came by itself, but the sentence is red, as an error |
| B, answered with a project instead | Dead end: the app stays on the home server, where there is no model to choose |
| C. Add project with a *sandbox* chosen as host | Paseo's own way, works to the end. With a sandbox kept ready under the name "New sandbox" nobody would have to ask the platform for anything, at the price of one idle sandbox per user. Only its parts were tried |

- The app goes on offering a host that reports `projectAdd` off, with "Update the host to add projects". So it can't be hidden.
- The Clone tab shows "GitHub CLI is not authenticated" unless the server turns its GitHub search off.
- The home server can refuse `plugin.*` to sandboxes with about 15 lines in `connected-hosts/session.ts`: a hostile plugin was then never offered, to an owner's device either, while ours worked.
