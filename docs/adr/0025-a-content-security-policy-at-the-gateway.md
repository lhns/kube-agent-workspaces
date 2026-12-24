# 0025 A Content-Security-Policy at the gateway

Status: Proposed

## Context

The gateway serves Paseo's web UI and the [user API](../user-api.md) under one origin, and sandboxes, where untrusted agents run, supply content the UI shows. A review found that such content could send data out through the user's browser, past the sandbox's proxy (outside images, HTML previews that navigate themselves), and that terminal output could read the user's clipboard. [0019](0019-a-user-resource-with-a-home-server.md) left the content the web UI renders unchecked.

## Decision

The gateway adds a `Content-Security-Policy` to what the home server and it itself send: nothing but this server. Inline scripts run by their hashes, which the gateway computes from each page, plus the fixed hash of Paseo's Mermaid frame. A page for which it can't make a policy is not passed on. A policy of the home server stays in force beside ours; ours then has no `form-action`, which would block the redirect of its sign-in pages. `Referrer-Policy: same-origin` goes on everything. There is no report-only mode and no switch.

What a header can't do is patched in Paseo (`patches/paseo/0004`): the terminal can set the clipboard but not read it, and provider icons from sandboxes are ignored.

## Consequences

- HTML previews are static: their scripts don't run. One that refreshes itself elsewhere turns blank.
- Outside images don't load: a Markdown preview shows a placeholder in their place, a chat nothing.
- Paseo's online changelog doesn't load, nor anything else from another server.
- `'unsafe-eval'` and inline styles stay: Paseo needs them. The policy limits where data can go, it is not a defence against injected code by itself.
- The Mermaid hash changes with Paseo releases; `test/mermaid-hash.sh` fails when it does.
- A proxy in front of the gateway must pass the headers on.
