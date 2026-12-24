# Accounts that belong to the user

> Read [accounts-and-models.md](accounts-and-models.md) first: it changes this design, and where they differ, it applies.

Read from source: this repo, Paseo 0.22.2, iron-proxy at our pinned 0.65.0, Codex `main`. Nothing was built or run. Sizes are estimates. `$P` = `(Paseo 0.22.2)\packages`, `$R` = `(this repository)`.

## 1. In short

- **An account is a Kubernetes object with its own Secret.** Only the controller writes and reads the Secret.
- **A sign-in runs in a short-lived pod.** The controller fetches the token from that pod. The browser only sees the link, and the code the user pastes goes the other way.
- **Sandboxes get a placeholder, and their proxy swaps it.** That is what grants already do.
- **Each account is an entry in Paseo's model selector.** No sandbox restart, and it works with today's sandbox images.
- **Claude first.** Codex keeps its sign-in per sandbox until one refresher per account is proven.
- **Drops from my last report:** the server half in the sandbox image, its metadata and the refused first message. The Paseo patches being built stay needed.

"Profiles" in Paseo's model selector are something else: saved presets of provider, model, mode and prompt, stored per sandbox. They are not accounts.

## 2. Store and User API

New object `Account`:

| Field | Content |
|---|---|
| `spec.owner`, `spec.provider` | immutable |
| `spec.label` | typed by the user |
| `spec.default` | one per provider; if several say so, the oldest wins |
| `spec.signIn` | `{id, code?}`. A new `id` asks for a sign-in. |
| `status` | `phase` (SigningIn, Ready, Failed), `link`, `message`, `signedInAt`, `expiresAt` |

- **Secret `account-<name>`**, owned by the Account, so Kubernetes removes it with the Account.
- **Ids are 8 random hex digits**, also in placeholders. The proxy replaces text, so a placeholder `…-work` would also match inside `…-work2`. Fixed length avoids that, and renaming changes nothing else.

| Request | Meaning |
|---|---|
| `GET accounts` | id, provider, label, default, phase, dates; never a token |
| `POST accounts` | `{provider, label?}`: creates one and starts the sign-in |
| `GET accounts/{id}` | asked every second by the dialog; holds the link |
| `POST accounts/{id}/sign-in` | sign in again, always allowed |
| `POST accounts/{id}/code` | the pasted code |
| `PATCH accounts/{id}` | `{label?, default?}` |
| `DELETE accounts/{id}` | remove, or cancel a new one |

**Rights**
- **Gateway:** create, get, list, patch and delete on `accounts`. Still none on Secrets.
- **Controller, new:** patch on Secrets, create and delete on Pods, read `accounts` and write their status. It can already read every Secret in the namespace by name.
- **A taken-over gateway** can't read a token. It could use an account through a sandbox it creates for that user, and it already can create those.

## 3. The sign-in run

**Pod:** the workspace image with a small runner instead of Paseo.
- No volume, no Kubernetes token, ends after 15 minutes.
- **I would give it no proxy of its own.** Only our runner and the vendor's program run there, no agent and no user code. A network rule is enough: public internet on port 443, DNS, and incoming only from the controller.

**Runner** (`image/account-login.js`, about 150 lines):
1. Runs `claude setup-token` in a terminal 1000 columns wide, so nothing wraps.
2. Offers three calls: state, code, result. All need a one-time key the controller made for this pod.
3. Keeps the terminal output in memory and logs none of it.
4. Takes the token from the output, tests it once with a tiny `claude -p`, and hands it over encrypted with that key.

**The flow**
1. The dialog creates the account. The controller starts the pod and copies the link to `status`.
2. The dialog shows "Open claude.ai" and the code field, as today. It checks the link against its list of vendor hosts again.
3. The gateway writes the code into the Account. The controller passes it on and deletes it from the object. The code alone is useless, because its counterpart exists only in the pod.
4. The controller fetches the token, writes the Secret, sets Ready and deletes the pod.

If a repeated sign-in fails or is cancelled, the old token stays in use. The new one replaces it only after the test passed.

Don't return the token through the pod's log or its termination message: both can be read by anyone who may view pods.

## 4. How accounts reach sandboxes

**Proxy** (`$R\internal\render\proxy.go`): an account is rendered like a grant with a Secret.
- Host `api.anthropic.com`, header `Authorization`, TLS required.
- The Secret comes in as an environment variable, and its value counts into the config hash as the LiteLLM key does.

**The one trap:** `api.anthropic.com` bypasses that proxy today. It is in `NO_PROXY`, and the hosts file points it to the proxy that never opens TLS (`$R\internal\render\sandbox.go:187`, `:339`). Changing that for the pod would need a restart. Set it in the provider entry instead, so only accounts take the opened path:

```json
"claude": {
  "label": "Claude (Work)",
  "env": { "CLAUDE_CODE_OAUTH_TOKEN": "placeholder-account-claude-default", "NO_PROXY": "localhost,127.0.0.1" }
},
"claude-1f3a9c02": {
  "extends": "claude", "label": "Claude (Private)",
  "env": { "CLAUDE_CODE_OAUTH_TOKEN": "placeholder-account-1f3a9c02" }
}
```

- **The default account sits on Paseo's own `claude` entry**, so nobody picks an entry that isn't signed in, and existing chats and profiles go on.
- Its placeholder never changes; the proxy decides which account it means. **So when one subscription runs out, changing the default moves running chats too**, without restarting them.
- Entries inherit `env` from what they extend (`$P\server\src\server\agent\provider-registry.ts:945`).

**Who writes the entries:** the `host-sync` container of the home server. It already watches a file from the controller and reaches every sandbox of the user.
- The CLI can edit configuration only locally (`$P\cli\src\commands\daemon\config.ts`), so host-sync needs Paseo's client library: `config.get()`, then `config.patch({providers, removeProviders})`. This applies at once, no `paseo reload`.
- It touches only its own entries. If the user has set their own `env` on `claude`, it leaves that one alone.
- The controller lists an account for a sandbox only once that sandbox's proxy has rolled out. Otherwise the first message would go out with the bare placeholder.

**Running chats**

| Event | First version | Later |
|---|---|---|
| Account added or removed | proxy restarts; an answer in progress can break off | same |
| Signed in again, or default changed | same | no interruption |

- **Later** means iron-proxy's `POST /v1/reload`, which exists in our version and also rereads secrets from files. It needs a small helper container in the proxy pod.
- A chat can also move to another account by picking its entry. Paseo then hands the conversation over to a new session (`provider-switch-turn.ts`).
- Removing the account a chat uses makes its next message fail.

**Which sandboxes:** all by default. First version: one switch per sandbox, "use this sandbox's own sign-in". A list of accounts per sandbox can follow.

**Existing sign-ins in sandboxes:** files stay untouched. Once the user has an account, the account wins in every sandbox, because Claude Code ranks the variable above a stored login. The switch above brings the old one back.

## 5. What the user sees

- **Composer, always visible:** a button with the current account's name. Its menu: Sign in again, Add account, Make default, Manage accounts. Switching is done in the model selector.
- **No account yet:** the button says "Sign in to Claude".
- **Accounts screen:** label, default, "Signed in on …, valid until …", rename, sign in again, remove.
- **Label:** the user types it, "Claude" and "Claude 2" are suggested. I found nothing that says `setup-token` reports an e-mail or plan, so don't promise either.
- **Before the year is over:** a note on button and screen from 30 days before. The date is the sign-in plus one year, by our own count.
- **Expired or revoked:** the plugin recognizes the login error in the failed chat and the button turns into "Sign in again". There is no check in the background, since it would cost usage. The menu entry works regardless of what we detect.
- **Removing:** say that the token stays valid at Anthropic until it is revoked there.
- **Usage:** none for these accounts at first. Paseo switches its usage display off for this kind of token (`paseo-src\plugins\claude-usage-source\server\usage.ts:598-609`). A reached limit shows as Claude's message in the chat.

**What an agent can do with an account it can't read:** send anything to Anthropic's API and use up the limits, from any program in the sandbox, with every account that sandbox may use. It can't take the token along, and access ends with the sandbox or the account. That is better than today, where it can read and copy the login.

## 6. Codex and GitHub

**Codex:**
- The external-token mode (`chatgptAuthTokens`) is not a file or variable. A host program passes tokens through Codex's app-server, and Codex keeps them in memory only. Paseo has no code for it.
- `CODEX_ACCESS_TOKEN` takes only personal access tokens (`at-…`) or agent identities, not a normal ChatGPT login.
- **Workable design, one refresher per account:** the same kind of pod runs every few days with the stored `auth.json`. It asks Codex itself to refresh (`account/read` with `refreshToken: true`), and the controller saves the new file before the pod ends. Sandboxes get an `auth.json` with stand-in tokens, and the proxy swaps the access token.
- **To prove first:** Codex accepts such a file, how long an access token lasts, the swap on WebSocket connections, and that chatgpt.com accepts requests that come through our proxy.
- **Until then:** sign in per sandbox, with the dialog that exists. iron-proxy's own refresh is no way out: it keeps a rotated refresh token only in memory, and each proxy would refresh separately.

**GitHub:** yes, it belongs here, as the second provider. A private repository could then be cloned at creation, because the first clone already goes through the sandbox's proxy.
- Git sends the token base64-encoded, so replacing a placeholder may not work. iron-proxy can instead add the header itself (`inject` with a `Basic` formatter).
- That allows one GitHub account per sandbox. Every program in the sandbox can then use it without asking.

**API address and key, or LiteLLM:** the same store fits as another kind of account, with a form instead of a sign-in run. That is a design of its own.

## 7. The two plugins

- **`sign-in`** stays generic: button, dialog, accounts screen. It stores nothing. On any Paseo host it signs in on that host through the hidden terminal.
- **The sandbox plugin** offers an account store. The sign-in plugin asks with a page event. If a store answers, it uses its functions: list, sign in, send code, rename, remove, set default.
- The dialog then works on one small interface with two implementations, terminal and store: `state()`, `sendCode()`, `cancel()`. About 60 lines.
- Codex stays on the terminal implementation for now, also in our sandboxes.

## 8. ADR 0029, Accounts belong to the user (replaces 0009)

1. Signing in once per sandbox was tiresome, and an agent could read the login.
2. A user's accounts are stored in the cluster, one Secret each, written only by the controller; sandboxes get placeholders that their proxy swaps.
3. Claude uses the one-year token of `claude setup-token`, made in a short-lived pod; the gateway and the browser never see it.
4. Codex stays signed in per sandbox until one refresher per account is proven.
5. Anthropic's terms bar developers from storing users' Claude credentials; the user knows and decided this for their own installation. The cluster's administrators can read the tokens.

## 9. Order, sizes, tests, risks

**Try first, by hand, before any code:**
1. In a running sandbox, add the provider entry from section 4 and put a real `setup-token` behind a grant. Does Claude answer through Paseo with that `NO_PROXY`? The placeholder was tested before, but I don't know over which path.
2. Record the raw output of `claude setup-token`: link, prompt, token, wrong code.
3. Does Paseo accept `env`, `label` and `extends` through `config.patch`, and does removing them restore the plain `claude` entry?

| Step | Content | Lines |
|---|---|---|
| 1 | `Account`, controller, sign-in pod and runner, network rules, rights | 700 |
| 2 | Proxy rendering and host-sync entries | 250 |
| 3 | User API and the store in the sandbox plugin | 300 |
| 4 | Button, menu and accounts screen in the sign-in plugin | 300 |
| 5 | Reload without interruption, accounts per sandbox | 250 |
| 6 | GitHub | 250 |
| 7 | Codex, after its tests | 400 or more |

**Smallest first version, Claude alone:** steps 1-3 plus a plain accounts list on the Sandboxes screen. Several accounts, the default and signing in again are already in it. Even smaller: one account per user. I wouldn't: the second one costs almost nothing, and the user asked for it.

**Tests**
- A stand-in `claude` that prints the recorded output: right code, wrong code, cancel, timeout.
- The token appears in no log, no object except its Secret, no gateway answer and no sandbox.
- Two accounts in one sandbox: a stand-in API sees the right token for each. After changing the default, the same running chat uses the other one.
- Signing in again replaces the token everywhere; a failed attempt leaves the old one.
- User A can't see, use or sign in user B's account. The gateway's role is refused on Secrets.
- A sandbox that was off gets the entries when it starts.

**Risks**
- **Terms:** Anthropic could object to stored tokens. The user's subscriptions would bear that.
- **Changed output** of `setup-token` breaks new sign-ins; stored tokens go on. Run the image test for it on every version change.
- **One store, more to lose:** whoever controls the controller or its namespace has all users' accounts. Encrypt Secrets at rest in the cluster.
- **Limits are shared:** every sandbox draws on the same subscription.
- **Inference only:** no Remote Control and no claude.ai connectors with these accounts. For those, use the sandbox's own sign-in.

