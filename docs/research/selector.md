# One selector for agent, account and model

Replaces the separate account button and the many "Claude Code · x" rows. Built after project-first is merged and the accounts API exists. Patch to Paseo's model picker (model-browser-panes*.ts) + our plugin.

- Left rail: agents only (Claude Code, Codex, OpenCode, omp). Entries `kaw-<harness>-…` don't get rail rows; they are grouped under the harness they extend.
- Right pane, top: accounts of that agent as a row of choices, then the models of the chosen account. "Signed in here" is the sign-in inside the sandbox; "Shared" the administrator's models. Last choice: "+ Add account".
- Choosing an account switches the provider entry. If the same model exists there it stays chosen, else the account's default.
- Toolbar pill: icon, model, and the account's name when there is more than one. The separate account button goes away.
- An account that ended: "Sign in again" in place of its models, not an error in the chat.
- In a running chat another account is another entry, so Paseo starts a new session with at most the last 80 history entries: say so before it happens.
- Phone: the same choices as three rows (Agent, Account, Model) in Agent settings, with Done.
- "+ Add account" opens the dialog: vendor, then sign in (subscription) or paste a key. Managing (rename, replace, delete, costs) on the Accounts screen.
- Without a home server/accounts API: Paseo's picker unchanged.
