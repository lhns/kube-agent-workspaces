# Signing in to an account with a dialog

Design for ADR 0032. Claude only. ChatGPT follows once a trial with a real account shows that LiteLLM works with its access token.

## Facts, checked with Claude Code 2.1.354 in the workspace image

- `script -qfec "stty cols 1000 rows 50; claude setup-token" /dev/null` runs it without a real terminal, with input from a pipe.
- The link comes whole in an OSC 8 sequence, `ESC ]8;id=…;https://claude.ai/oauth/authorize?… BEL`, and again as text. The other words are placed with cursor moves, so spaces are missing from the raw output.
- Then it prompts `>`. A malformed code answers "That doesn't look like the full code" and prompts again.
- Not seen yet: a well-formed wrong code, and success. The token is found by its form, `sk-ant-oat…`, not by its place.

## The service

`image/account-sign-in.js`: node, no dependencies, run in the workspace image with another command. State is in memory only.

| Request | Meaning |
|---|---|
| `POST /v1/sign-in` | `{user, provider, label}` for a new account or `{user, provider, account}` for a new token of one: starts, ends the user's earlier one, answers the state |
| `POST /v1/sign-in/state` | `{user, id}` |
| `POST /v1/sign-in/code` | `{user, id, code}` |
| `POST /v1/sign-in/cancel` | `{user, id}` |

State: `{id, state, link?, codeRefused?, account?, message?}` with `state` one of `starting`, `waiting` (link is there), `checking` (code sent), `done`, `failed`.

- Every request carries the chart's `accountsToken`, compared in constant time, as at the intake.
- One sign-in per user, 5 at once in all, 15 minutes each. An ended one is forgotten after 5 minutes.
- Each command runs in a process group of its own, with an empty HOME on a memory-backed volume that is removed after it, and with a fixed environment: PATH, HOME, TERM, LANG. Never the service's own, which holds the token.
- Output is kept in memory up to 256 KiB and never logged; what is logged is state changes and exit codes.
- The link is taken only from the OSC 8 sequence, and only if it is `https`, host `claude.ai`, `claude.com` or `platform.claude.com`, path ending in `/oauth/authorize`, without user, password or port. The browser checks it again with `allowedLink`.
- A code is one line of visible ASCII, at most 2048 characters. A text goes first and Enter a moment later: Claude Code reads what arrives at once as a paste.
- With the token: end the command, then call the intake: `create` with label and the provider's defaults, or `key` for an existing account. `done` only after the intake accepted it. If the intake says no, its message is shown; if it doesn't answer, three tries, then `failed`.

## Gateway

`POST accounts/sign-in`, `POST accounts/sign-in/state`, `POST accounts/sign-in/code`, `POST accounts/sign-in/cancel`, with the user filled in from the session, never from the body. The rules of the other account requests apply (CSRF, body limit, errors that don't quote the body). For `account`, the gateway checks ownership first; the intake checks again. `GET accounts` says `signIn: ["claude"]` when the service is configured, otherwise nothing, and the plugin then shows only pasting.

## Plugin

In "Add account", for a Claude subscription: a primary button "Sign in with Claude" and, below, "Paste a token instead". After it:

1. "Open claude.ai" (a button, and the link to copy), then a field "Paste the code from the page", and "Continue".
2. A refused code: "That code didn't work. Copy it again from the page."
3. Done: the step after saving that exists, which offers the restart.

Accounts page: "Sign in again" on Claude accounts, first in the row for one with a problem. It replaces the token and needs no restart. The failed account in the model selector offers it too.

Closing the dialog cancels. Reloading the page loses the dialog; the service ends the command by itself.

## Chart

- `accounts.signIn.enabled`, default true with `accounts.enabled`. Image: that of the default profile, `accounts.signIn.image` overrides it.
- Deployment with one replica, strategy Recreate, no service account token, non-root, read-only root, all capabilities dropped, memory-backed `emptyDir` for HOME and `/tmp`, requests 50m and 64 MiB, limit 1 GiB. Service on port 8083.
- NetworkPolicy: in from the gateway only; out to DNS, the controller's port 8082 and the public internet on 443, private ranges excepted. The controller's ingress rule also admits it.
- kube-vnet: joins `accounts` to reach the intake, and a new network `sign-in` where the gateway reaches it.
- No new rights in the cluster.

## Tests

- Service with a stand-in `claude` that prints the recorded output: right code, refused code, a code after a refused one, cancel, a second start, timeout, a link to another host, an intake that refuses or is away. The token is in no answer and no log; the child's environment lacks the service's token.
- The real `claude setup-token` in the image reaches `waiting` with a link (in `image/test.sh`).
- Gateway: another user's account, no user in the body, no service configured.
- Chart: rendered with and without; one rule per direction.
- Browser: sign in, refused code, sign in again, paste instead; on the phone too.
