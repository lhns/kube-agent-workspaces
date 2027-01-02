# Spec: what we want in Paseo

Agreed with the owner on 25 December 2026. It follows the owner's words since then. Every change to the interface names the line it fulfils, and a change without a line isn't built. A new wish becomes a line first.

## Rules

- **R1.** Paseo stays as it is. Where it has a control or a place for something, we use that.
- **R2.** We change Paseo for three reasons only: safety, something that can't work in a sandbox, or something Paseo doesn't have (sandboxes, accounts).
- **R3.** What we add looks and behaves like the Paseo control beside it. Buttons have one shape everywhere, Paseo's own.
- **R4.** When one of Paseo's own controls changes, the owner sees pictures of before and after, before the merge.
- **R5.** A line counts as done when a browser test has clicked through it on a computer and a phone, and it was tried on the cluster.
- **R6.** The browser's own boxes never appear, and no raw technical text reaches the user: a plain sentence says what is wrong and what helps.
- **R7.** The same thing has the same name and the same icon everywhere: an account's agent looks like that agent, with the account's name, in the selector, tabs, sidebar and settings. A name isn't repeated where it says nothing new, such as a sandbox called like its project.

## Projects

- **P1.** Create a project with a name of your choice. It gets a new sandbox, unless you choose one of yours under "More options". It is in the sidebar at once, with a spinner until it is ready.
- **P2.** Have several projects in one sandbox.
- **P3.** Remove a project without losing its sandbox. One dialog asks, in Paseo's look; for the last project of a sandbox it has a checkbox "Delete the sandbox too", which is on, as the sandbox can be restored.
- **P4.** The heading over the list in the sidebar is "Projects" while it is grouped by project. Then each project has a visible "+" for a new workspace in it, and the one at the top of the sidebar, which is easily taken for a new project, is gone. Everywhere else "workspace" stays Paseo's word.

## Sandboxes

- **S1.** Create a sandbox without a project.
- **S2.** See, start, stop, enlarge, delete and restore sandboxes on one page, reached from Paseo's Hosts menu at the bottom of the sidebar, which is called "Sandboxes" here and lists them with their state. There is no second icon.
- **S3.** See there which projects each sandbox holds, and what it costs.
- **S4.** When a limit of the cluster keeps a sandbox from starting, the page says which one in plain words and what helps, and it starts by itself once there is room.
- **S5.** The disk of a deleted sandbox is kept for 14 days, so that it can be restored, and then deleted for good. The day is shown beside it and said when deleting. The administrator can set another number of days, or keep them for ever.

## Accounts

- **A1.** Add a Claude subscription, a ChatGPT subscription, or an API key with its address. Several per vendor. Each vendor is listed once; where it can be used by subscription and by API key, that is chosen in the next step.
- **A2.** Sign in once for all sandboxes, and again at any time.
- **A3.** Choose the account where the model is chosen, and only there.
- **A4.** Accounts are managed in Paseo's settings. "Manage accounts" in the model selector leads there. Settings > Providers lists each agent once and only those that are installed; an account is no provider there.
- **A5.** Any Git server on the internet works by typing its address; nobody has to list it first. An SSH address such as `git@HOST:PATH` is turned into the https one, since sandboxes only connect over https. The address a user types for a project or an account is opened for that sandbox only, and an agent can't open one. Only servers on private networks need the administrator.
- **A6.** Git accounts: sign in to GitHub with a button and a code, and it stays signed in; for other servers such as Forgejo, address and token. Several are possible. Each sandbox has the ones chosen for it, since its projects share them, and none by default. A project from one of the accounts proposes that account, visibly, also when its address was pasted. Searching and copying private repositories then work everywhere, also into a new sandbox, and the token stays out of the sandboxes.
- **A7.** The model selector never says something about a sign-in that isn't so. It lists the user's accounts by name first, then "Provided: NAME" for the administrator's models. A sign-in that was made inside a sandbox shows only if it is there, as "This sandbox", last. With no account for an agent there is no list of models that wouldn't work, but one button to sign in, once for all sandboxes; for ChatGPT it is the sign-in of the sandbox until there are ChatGPT accounts.
- **A8.** When a sign-in is missing or has ended, the chat says so in a sentence with a button, not the vendor's error. What was typed isn't lost.
- **A9.** An account that is added, changed or removed counts in running sandboxes within about 10 seconds, without a restart and without breaking off a running answer.
- **A10.** Through an account an agent can do what it can when signed in directly, such as auto mode's checks at the vendor and web search. A new version of an agent is checked for this before it is published.

## Own setup

Agreed on 1 January 2027: [my-files.md](research/my-files.md). Nix comes later.

- **U1.** "My setup" is a page in the settings of both interfaces, with one place for its content: files for the home folder of your sandboxes, and a script that installs programs. It is general: a new tool, skill or setting is one more file, or a line in the script where a program keeps it in a file of its own. Nothing is taken from your computer, and no repository is fixed.
- **U2.** Each sandbox has a switch "Use my setup", also shown when it is created. It is on for new sandboxes, off for those from before, and as it last was for a restored one. Turned off, your files are taken out again. What the script installed stays, and the page says so.
- **U3.** What is set in a sandbox or a project wins over it, and your files there are never overwritten. Where a file of yours isn't used because of that, the page says so, with a button to use it. The page says that agents can read the setup, so no secrets.
- **U4.** A change of a file counts within seconds in new chats and commands, without a restart. An open chat keeps what it started with. The script runs when you change it, turn the setup on or ask for it, never because a file was saved.
- **U5.** One text with instructions reaches Claude, Codex, OpenCode and Oh My Pi. The page offers it as a start.
- **U6.** A setup can always be corrected or turned off from the interface. The script's result is shown for each sandbox.

## Model selector

- **M1.** The same dropdown as in the original Paseo at the same window width. New in it: the choice of account and "Add account".
- **M2.** Agent, account and model are chosen independently, where the vendor allows it.
- **M3.** Where the original shows its "Agent settings" sheet, so do we, with Account in it and a "Done" button as wide as the sheet.

## Voice

- **V1.** Dictation works in every sandbox, in the user's language.
- **V2.** Voice mode works in every sandbox.

## Costs

- **C1.** Costs are counted wherever that is possible, and shown per account and per sandbox.

## A second interface

- **F1.** Beside Paseo, an interface built from the source of T3 Code, under a name and icon of its own, off unless the administrator turns it on. The same sandboxes, projects and accounts work in both; each keeps its own chats.
- **F2.** First a small version: the sandboxes with their state, a project, a chat through the user's account. Then, without waiting for a decision: the Sandboxes page with delete and restore (S1 to S5), one dialog to remove a project with the sandbox as a checkbox (P3), the accounts page with models and Git (A1, A2, A4 to A7), and New project (P1). The rest after some weeks of use.
- **F3.** The rules here hold for it as well. A wish names the interface it is for.

## The phone app

Wished for on 2 January 2027; how is not agreed yet: [phone-app.md](research/phone-app.md).

- **H1.** Paseo's own app from the store reaches all of the user's sandboxes: projects, chats, questions, changes and terminals.
- **H2.** A new project can be made in it, and gets its own sandbox by itself. Choices about the sandbox, accounts and the setup stay in the browser.
- **H3.** Signing in works as in the browser, with the same user, and ends when the user is disabled. A phone can be signed out in the settings.
- **H4.** The way there is our own: part of the platform, without a service of others.
- **H5.** A sandbox can't run anything in the app, as in the browser (X1).

## Sign-in and layers

Wished for on 2 January 2027, planned in [0047](adr/0047-one-paseo-server-with-its-own-sign-in.md) and [layers.md](research/layers.md).

- **L1.** Paseo signs users in itself by OIDC, with the unmodified app too.
- **L2.** One Paseo server serves all users. Nobody sees or reaches anything of another user.
- **L3.** An interface can be swapped: what the platform does is behind one API, and no interface holds it.
- **L4.** An agent and its accounts are described once, not once for each interface.

## Safety

- **X1.** Nothing from a sandbox runs in the user's browser or reads their clipboard.
- **X2.** Secrets never reach a sandbox.

## Not shown, because it can't work here

- **N1.** The home server as a place for work, and links to `localhost`.
- **N2.** Paseo's hint "Set up worktree scripts".

## Our changes, checked against this

The app is built on [our fork of Paseo](https://github.com/lhns/paseo). "Fork" below: the change is there and has no patch here any more, or only the part named.

| Change | Line | What happens to it |
| --- | --- | --- |
| Patch 0001: no plugins from sandboxes | X1 | stays |
| Patch 0002: our plugin runs without asking | asked for by the owner | stays |
| Patch 0003: no work on the home server | N1 | stays |
| Patch 0003: "Add project" makes a sandbox | against R1, P1, P2 | gone; not yet tried on the cluster |
| Patch 0004: no icons from sandboxes. No clipboard reads: fork | X1 | stays |
| Patch 0005: account button in the message bar | twice, with A3 | goes once ChatGPT accounts work |
| Patch 0006: no `localhost` links | N1 | stays |
| No voice buttons where voice is off: fork | against V1, V2 | shows nothing any more once voice works |
| Patch 0008: a way out of a deleted sandbox | S2 | stays |
| Kept disks go after 14 days, with the day shown | S5 | new; not yet tried on the cluster |
| Patch 0009: removing the last project deletes the sandbox | P3 | only works out which sandboxes a removal empties |
| Paseo's confirmations are drawn in the app: fork. Patch 0018: they can have checkboxes and stay while they work | R6, P3 | new, every confirmation of the web app; owner to see before and after; not yet tried on the cluster |
| Patch 0019: one dialog removes a project and, ticked, its sandbox | P3 | new; owner to see before and after; not yet tried on the cluster |
| Patch 0020: the Hosts menu lists the sandboxes | S2, R1 | new; owner to see before and after; not yet tried on the cluster |
| "Done" in Agent settings: fork | M3 | as wide as the sheet; not yet tried on the cluster |
| Patch 0011: plugins learn the chosen model | only for 0005 | goes with it |
| Patch 0012: a deleted sandbox leaves the sidebar at once | S2 | stays |
| Patch 0013: selector by agent and account | A3, M1, M3 | opens as in the original at every width, plus the account; not yet tried on the cluster |
| "New project" opens the Sandboxes page | R1, P1 | gone: Paseo's own dialog, with a name, a new sandbox unless another is chosen under "More options"; creating tried on the cluster, the dialog itself not |
| GitHub sign-in in every sandbox | against A6, X2 | gone; a login from before is removed at the sandbox's next start; not yet tried on the cluster |
| Git accounts: added once, chosen per sandbox, the token in its proxy; search and copy without a sandbox | A6, X2 | new; not yet tried on the cluster or with a real account in the product |
| "Sandboxes" at the top of the sidebar | S2 | gone: it is the Hosts menu (patch 0020) |
| A page of our own for accounts | A4 | is "Accounts" in the settings menu (patch 0016); not yet tried on the cluster |
| Projects being set up, in the sidebar | P1 | stays |
| Patch 0014: plugins can add projects | P1 | stays; tried on the cluster |
| Patch 0015: Paseo's "Add project" sheet creates in a sandbox | P1, P2, S1 | new; not yet tried on the cluster |
| A typed public Git address works, also in a running sandbox; "Access" lists and closes the opened servers | A5 | new; not yet tried on the cluster |
| Patch 0017: plugins can use Paseo's button | R3 | new: all our buttons are Paseo's own; not yet tried on the cluster |
| Patches 0013 and 0022: the selector, its pill and the chat say sign-ins as they are | A7, A8 | new; owner to see before and after; not tried on the cluster or with a real sign-in |
| "Projects" as the heading; each project's row has its "+", the one at the top is gone: fork | P4 | new; owner to see before and after; not yet tried on the cluster |
| "Add account" lists each vendor once, subscription or API key in the next step | A1 | new; not yet tried on the cluster |
| What an account has used no longer reads like a price | C1 | new; not yet tried on the cluster |

| Browser's own boxes for confirming | against R6 | replaced in the web and desktop app: fork; phones keep their own |
| LiteLLM's filter lets through all that Claude Code sends, auto mode's checks included, and web search for Anthropic accounts; the image's CI runs the agents against it | A10 | new; not yet tried on the cluster or with a real account |
| Limits of the cluster in plain words, retried every 10 s | R6, S4 | new; not yet tried on the cluster |
| An account's entry has its agent's icon and name: fork. Patch 0024: also from a sandbox with an older Paseo, and after its account is removed | R7 | new; owner to see before and after; not yet tried on the cluster |
| Patch 0013: the model picker shows no grey `kaw-` or `litellm/` id | R6 | new; checked by a unit test only |
| No "Set up worktree scripts" card: fork | N2 | new; not yet tried on the cluster |
| Patch 0024: a workspace names its sandbox only where projects share it (also in the recent-project pills and the workspace switcher); New workspace offers every sandbox's projects and asks for the sandbox only where there is a choice; "New project" on a phone without the heading "Plugins" | R7, R3 | new; owner to see before and after; not yet tried on the cluster |
| "Deleted sandboxes" for kept disks; "Remove" and "Replace key/token" for both kinds of account, their cards alike; "Extra services" over the grants; no sandbox name before there is one | R7, R6 | new; not yet tried on the cluster |
| Patch 0025: a chat of a stopped sandbox says so in place of "Reconnecting", with Start, "Starting…" and "waiting for room", and goes on by itself; a sandbox that can't be reached shows no status dot | S2, R6 | new; owner to see before and after; not yet tried on the cluster |
| An account or agent chosen inside a chat is what the next new chat starts with: fork | A3, A7 | new; not yet tried on the cluster |
| Patch 0027: a chat on an account shows its model, not the shorter name that a sandbox's Paseo before 0.22.3 makes of it (claude-opus-5 for 5.6) | R7, R6 | new; not yet tried on the cluster |
| "Import session" lists each chat once: fork. Patch 0028: under its agent, without the history a switched chat was given | R6, R7 | new; owner to see before and after; not yet tried on the cluster |
| Patch 0029: a sandbox's agents offer no update: the image brings them | R2, R6 | new; not yet tried on the cluster |
| Patch 0030: no "Remove host", "Add route" or "Add host" for sandboxes in Settings | R2, S2 | new; not yet tried on the cluster |
| "New schedule" without any project offers one: fork. Patch 0031: under our sheet's name, "New project" | R6, R7 | new; not yet tried on the cluster |
| Patch 0032: no Fast switch for accounts' and provided models, where it changes nothing | R2, R6 | new; checked by a unit test only |
| Patch 0033: Settings > Providers of a sandbox lists each installed agent once, without its accounts and "+ Provider", and says where the accounts are | A4 | new; not yet tried on the cluster |
| Patch 0035: "Done" in Agent settings is the main button, and the tooltip of a project's "+" names the project | M3, P4 | goes once the fork has it |
| Patch 0034: the fork's own accounts page, sign-ins, "Add account" and notice don't show for sandboxes and the home server, whose accounts are the user's | A4, A7 | new; not yet tried on the cluster |
| Second interface: a Sandboxes page in Settings, in place of upstream's "Environments": state and reason, start, stop, enlarge, delete, restore, kept disks and their day, projects and cost, "New sandbox" | F2, S1 to S5, C1 | new; browser test on a computer and a phone against stand-ins; not yet tried on the cluster |
| Second interface: removing a project is one short question; for a sandbox's last project it has "Delete the sandbox too", ticked | P3 | new; the same |
| Second interface: an Accounts page for model and Git accounts, the Git account per sandbox under "Access"; the model picker's "Manage accounts" leads there, and without an account it has one button | A1, A2, A4 to A7, C1 | new; the same; no real account |
| Second interface: New project (from every "New project"), one request for sandbox and project, shown at once with what went wrong and "Try again" | P1, P2, A5 | new; the same, the sandbox's helper stood in for |
| Second interface: a sandbox from before it was switched on says so, with "Restart" | F2, R6 | new; the same |

## Order

1. Done, waiting for a look on the cluster: model selector as in the original, "Done", accounts in the settings, projects and sandboxes apart ([plan](projects-and-sandboxes.md)), any Git address by typing it.
2. Published with main.80, waiting for a look on the cluster: one dialog to remove a project, Sandboxes in the Hosts menu, limits in plain words, kept disks that go after 14 days, Git accounts.
3. Honest sign-ins in the model selector and the chat (built, waiting for a look on the cluster), and accounts that work without a restart (built, ADR 0038).
4. Own setup.
5. ChatGPT accounts, once the trial with a real one has worked.
6. Voice.
