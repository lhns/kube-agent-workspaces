# 0040 A second frontend beside Paseo

Status: Proposed (2026-12-27)

Adds to [0004](0004-paseo-as-the-first-frontend.md), [0017](0017-one-front-door-and-one-api.md) and [0025](0025-a-content-security-policy-at-the-gateway.md). Paseo stays as it is.

## Context

The owner wants T3 Code as a second frontend with the same features. Its client connects to every server directly, it has no plugins, and its own sign-in is no boundary in a sandbox, where agents run as the same user as the server and can replace it. A trial showed that its unchanged server runs in our sandboxes, that accounts are entries in its settings file, and that its web app needs few changes to work behind the gateway.

## Decision

- Both frontends serve the same sandboxes. `Workspace` and the user API get no field for it. It is off by default (`secondUI` in the chart), and then nothing differs.
- T3's server runs in the sandbox's one container beside Paseo, which stays the main process and starts it again if it ends. An image of its own, built on the workspace image, brings it; a profile names that image.
- One web app, built by us from a pinned T3 release and served by us, for all users, with a name and icons of its own. There is no home server for it.
- All traffic of sandboxes goes to one host of its own, which has neither the web app nor the user API. The gateway leads `/<sandbox>/` there to the caller's own sandbox and signs in with a constant credential. The browser holds no token. The gateway and the network rules are the boundary.
- Whatever answers in a sandbox is taken as hostile: only listed paths and headers pass, both ways, no redirects, and always a policy that lets nothing run or load.
- Our changes are a script of exact replacements, which stops when one doesn't match, and a package of our own. No fork and no patch files.
- Jobs that go on while the browser is closed belong to our backend, for both frontends.

Alternatives:

- *Sandboxes on the app's origin.* No second host and no rule at the sign-in proxy. But when we switched the header rules off, a hostile server's page read the CSRF token and changed things through the user API; on a host of its own the API refused it.
- *One host per sandbox.* It would part a user's sandboxes from each other, for a wildcard name and certificate. It can come later.
- *A second container in the pod.* It would keep T3's crashes and memory apart. But file locks don't hold between containers under gVisor, and a SQLite database written from both was damaged.
- *A kind per sandbox.* It saves memory, but the user would have to choose before knowing, and every list and dialog would carry it.

## Consequences

- The administrator adds two DNS names and lets the sign-in proxy pass `OPTIONS` for one of them; the session cookie must cover both.
- Each running sandbox needs about 0.3 to 0.7 GB more while it is on. If the pod reaches its memory limit, both frontends end.
- If the rules at the gateway fail, a hostile sandbox reaches the user's other sandboxes and can sign the user out, but not their accounts, opened servers and disks.
- Threads are not shared: a chat begun in one frontend isn't in the other, though its files are.
- Pages drawn by agents are static, and MCP apps don't work.
- Every wish for the interface names the frontend it is for. For both, it costs nearly twice.
- T3 releases weekly with thousands of changes. We follow every few weeks, and its database can't go back to an older version.
- The gateway holds sessions of the sandboxes in memory, and still reads no Secret.
