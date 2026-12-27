// Ours: the user's Git accounts (ADR 0035), in the words of Paseo's plugin
// (plugin/client/account/git.tsx). A token is kept in the dialog only.
import { useState } from "react";

import { SettingsSection } from "../components/settings/settingsLayout";
import { Badge } from "../components/ui/badge";
import { Button } from "../components/ui/button";
import { api } from "./api";
import { pendingSignIn, type PendingSignIn } from "./rules/client/account/model";
import { ApiError, type Accounts, type GitAccount, type Workspace } from "./rules/client/api";
import { accountHost, accountName, typedServer, usedByText } from "./rules/client/model";
import { SignIn } from "./SignIn";
import { Ask, Field, Modal, Said, Text, useAction } from "./ui";

const forgejoHelp =
  'Forgejo: under Settings, Applications, generate a token with access to all repositories and these permissions: repository "Read and write", issue "Read and write", user "Read".';
const gitHubHelp =
  "Create a fine-grained token on GitHub for the repositories your agents may use, with read and write access to contents and pull requests.";
const tokenPage = "https://github.com/settings/personal-access-tokens/new";

type Asked = { what: "add" } | { what: "remove" | "key"; account: GitAccount } | { what: "sign-in"; pending: PendingSignIn } | null;

const here = "git-accounts";

export function GitAccounts({ git, sandboxes, onDone }: { git: NonNullable<Accounts["git"]>; sandboxes: Workspace[]; onDone(): void }) {
  // A sign-in under way when the page went comes back.
  const [asked, setAsked] = useState<Asked>(() => {
    const left = pendingSignIn(localStorage, here);
    if (!left) return null;
    return left.account ? { what: "sign-in", pending: left } : { what: "add" };
  });
  const close = () => setAsked(null);
  const closing = { onClose: close, onDone };
  return (
    <SettingsSection
      title="Git accounts"
      description="Your sandboxes use only the accounts you choose for them, and never see the token."
      headerAction={
        <Button size="sm" onClick={() => setAsked({ what: "add" })}>
          Add Git account
        </Button>
      }
      variant="plain"
    >
        <div className="space-y-3 px-3 sm:px-4">
        {git.accounts.length ? null : <Text tone="normal">No Git accounts yet.</Text>}
        <ul className="flex flex-col gap-3">
          {git.accounts.map((account) => (
            <li key={account.id} className="space-y-2 rounded-xl border p-4" data-git-account={account.login}>
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h3 className="wrap-anywhere min-w-0 font-semibold text-sm">{accountName(account)}</h3>
                <Badge variant={account.signInNeeded ? "error" : "success"} size="sm">
                  {account.signInNeeded ? "Problem" : "Ready"}
                </Badge>
              </div>
              <Text>{usedByText(sandboxes, account.id)}</Text>
              {account.signInNeeded ? <Text tone="danger">{`${accountHost(account)} ended this sign-in.`}</Text> : null}
              <div className="flex flex-wrap gap-2 pt-1">
                {!account.pasted && git.signIn ? (
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => setAsked({ what: "sign-in", pending: { at: here, provider: "github", label: account.login, account: account.id } })}
                  >
                    Sign in again
                  </Button>
                ) : (
                  <Button size="sm" variant="outline" onClick={() => setAsked({ what: "key", account })}>
                    Replace token
                  </Button>
                )}
                <Button size="sm" variant="destructive-outline" onClick={() => setAsked({ what: "remove", account })}>
                  Remove
                </Button>
              </div>
            </li>
          ))}
        </ul>
        </div>
      {asked?.what === "add" ? <AddGitAccountDialog signIn={git.signIn} {...closing} /> : null}
      {asked?.what === "sign-in" ? <SignIn pending={asked.pending} onSignedIn={onDone} onClose={close} /> : null}
      {asked?.what === "key" ? <NewToken account={asked.account} {...closing} /> : null}
      {asked?.what === "remove" ? <Remove account={asked.account} used={usedByText(sandboxes, asked.account.id)} {...closing} /> : null}
    </SettingsSection>
  );
}

function NewToken({ account, ...closing }: { account: GitAccount; onClose(): void; onDone(): void }) {
  const [key, setKey] = useState("");
  return (
    <Ask
      title={`Replace the token of ${accountName(account)}`}
      action="Replace"
      ready={key.trim() !== ""}
      onSubmit={() => api.replaceKey(account.id, key.trim())}
      {...closing}
    >
      <Field label="Token" type="password" autoComplete="off" autoFocus value={key} onChange={(e) => setKey(e.target.value)} />
      <Text>Your sandboxes use it within two minutes.</Text>
    </Ask>
  );
}

function Remove({ account, used, ...closing }: { account: GitAccount; used: string; onClose(): void; onDone(): void }) {
  const host = accountHost(account);
  const names = used.startsWith("Used by ") ? used.slice("Used by ".length) : "";
  return (
    <Ask title={`Remove ${accountName(account)}?`} action="Remove" danger onSubmit={() => api.deleteAccount(account.id)} {...closing}>
      {names ? <Text tone="normal">{`${names} can no longer reach its private repositories.`}</Text> : null}
      <Text tone="normal">
        {account.pasted
          ? `The token stays valid until you delete it on ${host}.`
          : 'To end it on GitHub too, remove "GitHub CLI" there under Settings, Applications. That also signs out gh on your own computers.'}
      </Text>
    </Ask>
  );
}

// GitHub, by signing in or a token, or another server by address and token.
function AddGitAccountDialog({ signIn, onClose, onDone }: { signIn: boolean; onClose(): void; onDone(): void }) {
  const { busy, error, run } = useAction();
  const [github, setGithub] = useState(true);
  const [pasting, setPasting] = useState(!signIn);
  const [asked, setAsked] = useState(false);
  // One left under way here is taken up again.
  const [signingIn, setSigningIn] = useState<PendingSignIn | undefined>(() => {
    const left = pendingSignIn(localStorage, here);
    return left && !left.account ? left : undefined;
  });
  const [server, setServer] = useState("");
  const [key, setKey] = useState("");
  const [username, setUsername] = useState("");
  const [needsName, setNeedsName] = useState(false);
  const [added, setAdded] = useState<GitAccount | null>(null);
  const ready = key.trim() !== "" && (github || server.trim() !== "") && (!needsName || username.trim() !== "");

  const add = () =>
    ready &&
    run(async () => {
      // An SSH form of the address names the same server.
      const typed = github ? null : typedServer(server);
      if (typed && "error" in typed) throw new Said(typed.error);
      try {
        const account = await api.addGitAccount(
          typed
            ? { provider: "git", server: typed.server, key: key.trim(), ...(needsName ? { username: username.trim() } : {}) }
            : { provider: "github", key: key.trim() },
        );
        setKey("");
        setAdded(account);
        onDone();
      } catch (e) {
        // A server that isn't Forgejo also wants to know who is asking.
        if (!(e instanceof ApiError && e.field === "username" && !needsName)) throw e;
        setNeedsName(true);
      }
    });

  const cancel = (
    <Button type="button" variant="outline" onClick={onClose}>
      Cancel
    </Button>
  );
  if (signingIn) return <SignIn pending={signingIn} onSignedIn={onDone} onClose={onClose} />;
  if (added) {
    return (
      <Modal title="Account added" onClose={onClose} footer={<Button type="button" onClick={onClose}>Done</Button>}>
        <Text tone="normal">{`Added ${accountName(added)}. Choose it for a sandbox under Access.`}</Text>
      </Modal>
    );
  }
  if (asked) {
    return (
      <Modal
        title="Sign in to GitHub"
        onClose={onClose}
        footer={
          <>
            {cancel}
            <Button type="button" onClick={() => setSigningIn({ at: here, provider: "github", label: "GitHub" })}>
              Continue
            </Button>
          </>
        }
      >
        <Text tone="normal">Agents in the sandboxes you choose can then read and change every repository this GitHub account can, private ones too.</Text>
      </Modal>
    );
  }
  const signsIn = github && !pasting;
  return (
    <Modal
      title="Add Git account"
      onClose={onClose}
      onSubmit={() => (signsIn ? setAsked(true) : void add())}
      footer={
        <>
          {cancel}
          {signsIn ? (
            <Button type="submit">Sign in to GitHub</Button>
          ) : (
            <Button type="submit" disabled={busy || !ready}>
              {busy ? "Checking…" : "Add"}
            </Button>
          )}
        </>
      }
    >
      <div className="flex gap-2" role="group" aria-label="Server">
        {[true, false].map((on) => (
          <Button key={String(on)} type="button" size="sm" variant={github === on ? "default" : "outline"} aria-pressed={github === on} onClick={() => setGithub(on)}>
            {on ? "GitHub" : "Other server"}
          </Button>
        ))}
      </div>
      {signsIn ? (
        <Button type="button" variant="ghost" size="sm" onClick={() => setPasting(true)}>
          Paste a token instead
        </Button>
      ) : (
        <>
          {github ? (
            <>
              <Text tone="normal">{gitHubHelp}</Text>
              <Button type="button" size="sm" variant="outline" onClick={() => void window.open(tokenPage, "_blank", "noopener,noreferrer")}>
                Open github.com
              </Button>
            </>
          ) : (
            <Field
              label="Address"
              placeholder="https://git.example.org"
              inputMode="url"
              value={server}
              onChange={(e) => {
                setServer(e.target.value);
                setNeedsName(false);
              }}
            />
          )}
          <Field label="Token" type="password" autoComplete="off" value={key} onChange={(e) => setKey(e.target.value)} {...(github ? {} : { hint: forgejoHelp })} />
          {needsName && !github ? (
            <>
              <Text tone="normal">This server also needs your user name. Its repositories can't be searched here; paste their address instead.</Text>
              <Field label="User name" autoFocus value={username} onChange={(e) => setUsername(e.target.value)} />
            </>
          ) : null}
          {error ? <Text tone="danger" data-testid="kaw-dialog-error">{error}</Text> : null}
        </>
      )}
    </Modal>
  );
}
