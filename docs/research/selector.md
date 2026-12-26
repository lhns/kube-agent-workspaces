# One selector for agent, account and model

Replaces the separate account button and the many "Claude Code · x" rows. Built after project-first is merged and the accounts API exists. Patch to Paseo's model picker (model-browser-panes*.ts) + our plugin.

- Left rail: agents only (Claude Code, Codex, OpenCode, omp). Entries `kaw-<harness>-…` don't get rail rows; they are grouped under the harness they extend.
- Right pane, top: accounts of that agent as a row of choices, then the models of the chosen one. The user's accounts by name, then "Provided: NAME" (the administrator's models; the vendor's or model's name where they are of one), then "This sandbox", the login inside the sandbox, only if it is there. Last choice: "+ Add account".
- Where the user has no account of an agent and the sandbox no login, one button in place of the models: Claude signs in once for all sandboxes, ChatGPT in the sandbox until there are ChatGPT accounts.
- Toolbar pill: icon, model, and the account's name when there is more than one; "Claude · Sign in" where nothing of the user's own works. The separate account button goes away.
- A new chat never starts on a sign-in known to be missing: the account used last, else the first, else the provided models. A chat whose account is gone or signed out keeps its place and says so.
- A turn that failed for want of a sign-in shows a card in place of the error, with the button that helps, and sends the message again with one click. Above the message box the same is said before a message would fail.
- OpenCode and Oh My Pi have the same row. "+ Add account" offers there the vendors that work in them, and where the user has a Claude subscription a muted line says that it only works in Claude. A model's id isn't shown where it only repeats its name.
- In a running chat another account is another entry, so Paseo starts a new session with at most the last 80 history entries: say so before it happens.
- Phone: the same choices as three rows (Agent, Account, Model) in Agent settings, with Done.
- "+ Add account" opens the dialog: vendor, then sign in (subscription) or paste a key. Managing (rename, replace, delete, costs) on the Accounts screen.
- Without a home server/accounts API: Paseo's picker unchanged.

## What the sandbox's own login is read from

- Claude Code: Paseo's diagnostic of it, which holds what `claude auth status` says. That also covers a key in the sandbox's environment.
- Codex: whether `~/.codex/auth.json` exists, by listing the directory. Names and times only; nothing is read. A key in the environment doesn't sign Codex in.
- Both call an expired login signed in (tried with made-up ones). So a turn that failed for want of a sign-in outranks them until a newer login is written or a sign-in finished. "This sandbox" means a login is stored, not that the vendor still takes it.
- OpenCode and omp: nothing says; they list only the models they can use, so "This sandbox" stands for those.
- What failed turns print, from the harnesses of the image: `plugin/test/fixtures/auth-errors.json`. Claude Code gives them all the code `authentication_failed`; Codex gives a refused request the code of a lost connection, so its words are looked at.
