# Signing in to an account with a dialog

Design for ADR 0032. Claude only. ChatGPT follows once a trial with a real account shows that LiteLLM works with its access token.

## Facts, checked with Claude Code 2.1.354 in the workspace image

- `script -qfec "stty cols 1000 rows 50; claude setup-token" /dev/null` runs it without a real terminal, with input from a pipe.
- The link comes whole in an OSC 8 sequence, `ESC ]8;id=…;https://claude.ai/oauth/authorize?… BEL`, and again as text. The other words are placed with cursor moves, so spaces are missing from the raw output.
- Then it prompts `>`. A malformed code answers "That doesn't look like the full code" and prompts again.
- A well-formed wrong code answers "OAuth error: That code wasn't accepted … Press Enter to retry", without a prompt. After Enter come a link and the prompt again.
- Not seen yet: success. The token is found by its form, `sk-ant-oat…`, not by its place.

## The service

`image/account-sign-in.js`: node, no dependencies, run in the workspace image with another command. State is in memory only.

| Request | Meaning |
|---|---|
| `POST /v1/sign-in` | `{user, provider, label}` for a new account or `{user, provider, account}` for a new token of one: starts, ends the user's earlier one, answers the state |
| `POST /v1/sign-in/state` | `{user, id}` |
| `POST /v1/sign-in/code` | `{user, id, code}` |
| `POST /v1/sign-in/cancel` | `{user, id}` |

State: `{id, state, link?, codeRefused?, account?, message?}`, never with anything the command printed but the link, with `state` one of `starting`, `waiting` (link is there), `checking` (code sent), `done`, `failed`.

- Every request carries the chart's `accountsToken`, compared in constant time, as at the intake.
- One sign-in per user, 10 at once in all (5 took 290 MB), 15 minutes each. An ended one is forgotten after 5 minutes.
- Each command runs in a process group of its own, with an empty HOME on a memory-backed volume that is removed after it, and with a fixed environment: PATH, HOME, TERM, LANG, `DISABLE_UPDATES=1`. That keeps the service's token out by accident only: a program of the same user can read it. The vendor's command, pinned with the image, is trusted with it.
- Output is kept in memory up to 256 KiB and never logged; what is logged is state changes and exit codes.
- The link is taken only from the OSC 8 sequence, and only if it is `https`, host `claude.ai`, `claude.com` or `platform.claude.com`, path ending in `/oauth/authorize`, without user, password or port. The browser checks it again with `allowedLink`.
- After a refused code: Enter if it says "Press Enter to retry", then the newest link, and `waiting` again with `codeRefused`. `checking` lasts a minute at most, then `failed`.
- A code is one line of visible ASCII, at most 2048 characters. A text goes first and Enter a moment later: Claude Code reads what arrives at once as a paste.
- The token counts only once another character follows it, or the command has ended: a read can stop in its middle.
- With the token: end the command, then call the intake: `create` with label and the provider's defaults, or `key` for an existing account. `done` only after the intake accepted it. If the intake says no, its message is shown. `key` is repeated up to three times. `create` is repeated only if the connection was refused or the answer was 503, for a lost answer may hide an account: then "Check your accounts: it may have been added." Once there is a token, cancel and a new start wait for it to be stored.

## Gateway

`POST accounts/sign-in`, `POST accounts/sign-in/state`, `POST accounts/sign-in/code`, `POST accounts/sign-in/cancel`, with the user filled in from the session, never from the body. The rules of the other account requests apply (CSRF, body limit, errors that don't quote the body). Before a sign-in starts, the gateway refuses what the intake would refuse after it, when the token is already made:

- another provider than `claude`, or an `account` that is not the user's or not of that provider. `CheckKey` also refuses `sk-ant-oat…` for every other provider, so that no subscription's token goes to another vendor.
- a bad label, or as many accounts as a user may have.

The intake checks again. Its `replaceKey` makes the Secret if it is missing, as its message to the user already promises.
 `GET accounts` says `signIn: ["claude"]` when the service is configured, otherwise nothing, and the plugin then shows only pasting.

## Plugin

In "Add account", for a Claude subscription: a primary button "Sign in with Claude" and, below, "Paste a token instead". After it:

1. "Open claude.ai" (a button, and the link to copy), then a field "Paste the code from the page", and "Continue".
2. A refused code: "That code didn't work. Open the page again and copy the new code."
3. Done: the step after saving that exists, which offers the restart.

Accounts page: "Sign in again" on every Claude account, and beside a test the vendor refused. It replaces the token and needs no restart. That a login has ended is not noticed by itself: the chat shows Claude's error.

Closing the dialog cancels. The user leaves the page for the code, and a phone may drop it meanwhile: the browser keeps the id in `sessionStorage`, as the sign-in in a sandbox does, and the dialog comes back.

## Chart

- `accounts.signIn.image` switches it on: a workspace image of this release. No fallback, since a profile's image may lack the script. Pull secrets: `config.imagePullSecrets`, as for workspaces. `command` is set, with tini, since the image's entrypoint sets up a Paseo.
- Deployment with one replica, strategy Recreate, no service account token, non-root, read-only root, all capabilities dropped, memory-backed `emptyDir` for HOME and `/tmp`, requests 50m and 64 MiB, limit 1 GiB. Service on port 8083.
- NetworkPolicy: in from the gateway only; out to DNS, the controller's port 8082 and the public internet on 443, private ranges excepted. The controller's ingress rule also admits it.
- kube-vnet: joins `accounts` to reach the intake, and a new network `sign-in` where the gateway reaches it.
- No new rights in the cluster.

## Tests

- Service with a stand-in `claude` that prints the recorded output: right code, both kinds of refused code, a code after each, a token split between two reads, cancel, cancel while storing, a lost answer to `create`, a second start, timeout, a link to another host, an intake that refuses or is away. The token is in no answer and no log, and the command is gone after each end.
- The real `claude setup-token` in the image reaches `waiting` with a link (in `image/test.sh`).
- Gateway: another user's account, an account of another provider, too many accounts, no user in the body, no service configured.
- Chart: rendered with and without; one rule per direction.
- Browser: sign in, refused code, sign in again, a reload in between, paste instead; on the phone too.
