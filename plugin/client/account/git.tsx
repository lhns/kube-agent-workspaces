// The user's Git accounts (ADR 0035): the section of the Accounts settings, and the dialog that
// adds one, which New project and a project's page open too. A token is kept in the dialog only.
import { openExternalUrl } from "@getpaseo/plugin/client";
import { Modal, SettingsCard } from "@getpaseo/plugin/client/ui";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Text, View } from "react-native";
import { ApiError, type Accounts, type GitAccount } from "../api";
import { Button, GitIcon, message, Note, Segmented, useAction, type Theme } from "../controls";
import { api } from "../data";
import { Dialog, Field } from "../dialogs";
import { accountHost, accountName, forgeOf, typedServer, usedByText } from "../model";
import { store } from "../open";
import { useRefreshAccounts } from "./data";
import { Section } from "./section";
import { pendingSignIn, type PendingSignIn } from "./model";
import { AccountSignIn } from "./sign-in";

const forgejoHelp =
  'Forgejo: under Settings, Applications, generate a token with access to all repositories and these permissions: repository "Read and write", issue "Read and write", user "Read".';
const gitHubHelp =
  "Create a fine-grained token on GitHub for the repositories your agents may use, with read and write access to contents and pull requests.";

type Asked = { what: "add" } | { what: "remove" | "key"; account: GitAccount } | { what: "sign-in"; pending: PendingSignIn } | null;

const here = "git-accounts";

export function GitAccounts({ theme, git }: { theme: Theme; git: NonNullable<Accounts["git"]> }) {
  // A sign-in under way when the page went comes back.
  const [asked, setAsked] = useState<Asked>(() => {
    const left = pendingSignIn(store(), here);
    if (!left) return null;
    return left.account ? { what: "sign-in", pending: left } : { what: "add" };
  });
  const sandboxes = useQuery({ queryKey: ["git-used-by"], queryFn: api.workspaces, retry: false, refetchOnMount: "always" }).data ?? [];
  const close = () => setAsked(null);
  return (
    <>
      <Section
        theme={theme}
        testID="kaw-git-accounts"
        title="Git accounts"
        line="Your sandboxes use only the accounts you choose for them, and never see the token."
        add={<Button testID="kaw-add-git-account" kind="primary" label="Add Git account" onPress={() => setAsked({ what: "add" })} />}
        empty={git.accounts.length ? null : { testID: "kaw-no-git-accounts", text: "No Git accounts yet." }}
      >
        <SettingsCard>
          {git.accounts.map((account) => (
            <View
              key={account.id}
              testID={`kaw-git-account-${account.id}`}
              style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 8, padding: 16 }}
            >
              <View style={{ flexGrow: 1, flexShrink: 1, flexBasis: 220, gap: 4 }}>
                <View style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
                  <GitIcon forge={forgeOf(account)} color={theme.colors.foregroundMuted} />
                  <Note theme={theme} tone="normal">
                    {accountName(account)}
                  </Note>
                </View>
                <Note theme={theme}>{usedByText(sandboxes, account.id)}</Note>
                {account.signInNeeded ? (
                  <Note theme={theme} tone="danger" testID={`kaw-git-ended-${account.id}`}>
                    {`${accountHost(account)} ended this sign-in.`}
                  </Note>
                ) : null}
              </View>
              <View style={{ flexDirection: "row", gap: 8 }}>
                {!account.pasted && git.signIn ? (
                  <Button
                    testID={`kaw-git-sign-in-${account.id}`}
                    label="Sign in again"
                    onPress={() => setAsked({ what: "sign-in", pending: { at: here, provider: "github", label: account.login, account: account.id } })}
                  />
                ) : (
                  <Button testID={`kaw-git-key-${account.id}`} label="New token" onPress={() => setAsked({ what: "key", account })} />
                )}
                <Button testID={`kaw-git-remove-${account.id}`} kind="remove" label="Remove" onPress={() => setAsked({ what: "remove", account })} />
              </View>
            </View>
          ))}
        </SettingsCard>
      </Section>
      {asked?.what === "add" ? <AddGitAccountDialog theme={theme} signIn={git.signIn} at={here} onClose={close} /> : null}
      {asked?.what === "sign-in" ? <AccountSignIn theme={theme} pending={asked.pending} onClose={close} /> : null}
      {asked?.what === "key" ? <NewTokenDialog theme={theme} account={asked.account} onClose={close} /> : null}
      {asked?.what === "remove" ? <RemoveDialog theme={theme} account={asked.account} sandboxes={usedByText(sandboxes, asked.account.id)} onClose={close} /> : null}
    </>
  );
}

export function NewTokenDialog({ theme, account, onClose }: { theme: Theme; account: GitAccount; onClose(): void }) {
  const refresh = useRefreshAccounts();
  const [key, setKey] = useState("");
  return (
    <Dialog
      theme={theme}
      title={`New token for ${accountName(account)}`}
      action="Replace"
      ready={key.trim() !== ""}
      onSubmit={async () => {
        await api.replaceKey(account.id, key.trim());
        await refresh();
      }}
      onClose={onClose}
    >
      <Field theme={theme} testID="kaw-git-token" label="Token" secureTextEntry autoFocus value={key} onChangeText={setKey} />
      <Note theme={theme}>Your sandboxes use it within two minutes.</Note>
    </Dialog>
  );
}

function RemoveDialog({ theme, account, sandboxes, onClose }: { theme: Theme; account: GitAccount; sandboxes: string; onClose(): void }) {
  const refresh = useRefreshAccounts();
  const host = accountHost(account);
  const used = sandboxes.startsWith("Used by ") ? sandboxes.slice("Used by ".length) : "";
  return (
    <Dialog
      theme={theme}
      title={`Remove ${accountName(account)}?`}
      action="Remove"
      kind="danger"
      onSubmit={async () => {
        await api.deleteAccount(account.id);
        await refresh();
      }}
      onClose={onClose}
    >
      {used ? (
        <Note theme={theme} tone="normal">
          {`${used} can no longer reach its private repositories.`}
        </Note>
      ) : null}
      <Note theme={theme} tone="normal">
        {account.pasted
          ? `The token stays valid until you delete it on ${host}.`
          : 'To end it on GitHub too, remove "GitHub CLI" there under Settings, Applications. That also signs out gh on your own computers.'}
      </Note>
    </Dialog>
  );
}

// Adds a Git account: GitHub, by signing in or a token, or another server by address and token.
export function AddGitAccountDialog({
  theme,
  signIn,
  at,
  host,
  onClose,
}: {
  theme: Theme;
  // Whether GitHub can be signed in to here.
  signIn: boolean;
  // Where this dialog is, so that a sign-in comes back to it (model.ts).
  at: string;
  // The server it was asked for, chosen first.
  host?: string | undefined;
  onClose(): void;
}) {
  const refresh = useRefreshAccounts();
  const { busy, error, run } = useAction();
  const [kind, setKind] = useState<"github" | "git">(host && host !== "github.com" ? "git" : "github");
  const [pasting, setPasting] = useState(!signIn);
  const [asked, setAsked] = useState(false);
  // One left under way here is taken up again.
  const [signingIn, setSigningIn] = useState<PendingSignIn | undefined>(() => {
    const left = pendingSignIn(store(), at);
    return left && !left.account ? left : undefined;
  });
  const [server, setServer] = useState(host && host !== "github.com" ? `https://${host}` : "");
  const [key, setKey] = useState("");
  const [username, setUsername] = useState("");
  const [needsName, setNeedsName] = useState(false);
  const [added, setAdded] = useState<GitAccount | null>(null);
  const github = kind === "github";
  const ready = key.trim() !== "" && (github || server.trim() !== "") && (!needsName || username.trim() !== "");

  const add = () =>
    run(async () => {
      // An SSH form of the address names the same server.
      const typed = github ? null : typedServer(server);
      if (typed && "error" in typed) throw new Error(typed.error);
      try {
        const account = await api.addGitAccount(
          github
            ? { provider: "github", key: key.trim() }
            : { provider: "git", server: typed!.server, key: key.trim(), ...(needsName ? { username: username.trim() } : {}) },
        );
        setKey("");
        setAdded(account);
        await refresh();
      } catch (e) {
        // A server that isn't Forgejo also wants to know who is asking.
        if (!(e instanceof ApiError && e.field === "username" && !needsName)) throw e;
        setNeedsName(true);
      }
    });

  if (signingIn) return <AccountSignIn theme={theme} pending={signingIn} onClose={onClose} />;
  if (added) {
    return (
      <Modal title="Account added" open onOpenChange={(open) => !open && onClose()}>
        <Modal.Content>
          <Note theme={theme} tone="normal" testID="kaw-added">
            {`Added ${accountName(added)}. Choose it for a sandbox under Access, or in New project.`}
          </Note>
          <View style={{ flexDirection: "row", justifyContent: "flex-end" }}>
            <Button testID="kaw-added-done" kind="primary" label="Done" onPress={onClose} />
          </View>
        </Modal.Content>
      </Modal>
    );
  }
  if (asked) {
    return (
      <Modal title="Sign in to GitHub" open onOpenChange={(open) => !open && onClose()}>
        <Modal.Content>
          <Note theme={theme} tone="normal">
            Agents in the sandboxes you choose can then read and change every repository this GitHub account can, private ones too.
          </Note>
          <View style={{ flexDirection: "row", gap: 8 }}>
            <Button wide testID="kaw-cancel" label="Cancel" onPress={onClose} />
            <Button wide testID="kaw-confirm" kind="primary" label="Continue" onPress={() => setSigningIn({ at, provider: "github", label: "GitHub" })} />
          </View>
        </Modal.Content>
      </Modal>
    );
  }
  return (
    <Modal title="Add Git account" open onOpenChange={(open) => !open && onClose()}>
      <Modal.Content>
        <Segmented<"github" | "git">
          value={kind}
          onValueChange={setKind}
          options={[
            { value: "github", label: "GitHub", testID: "kaw-git-github", icon: ({ color, size }) => <GitIcon forge="github" color={color} size={size} /> },
            { value: "git", label: "Other server", testID: "kaw-git-other", icon: ({ color, size }) => <GitIcon color={color} size={size} /> },
          ]}
        />
        {github && !pasting ? (
          <>
            <Button testID="kaw-sign-in" kind="primary" label="Sign in to GitHub" onPress={() => setAsked(true)} />
            <Button testID="kaw-paste" label="Paste a token instead" onPress={() => setPasting(true)} />
            <Button testID="kaw-cancel" label="Cancel" onPress={onClose} />
          </>
        ) : (
          <>
            {github ? (
              <>
                <Note theme={theme} tone="normal">
                  {gitHubHelp}
                </Note>
                <View style={{ alignItems: "flex-start" }}>
                  <Button testID="kaw-git-open-github" label="Open github.com" onPress={() => void openExternalUrl("https://github.com/settings/personal-access-tokens/new")} />
                </View>
              </>
            ) : (
              <Field
                theme={theme}
                testID="kaw-git-server"
                label="Address"
                placeholder="https://git.example.org"
                keyboardType="url"
                defaultValue={server}
                onChangeText={(value) => {
                  setServer(value);
                  setNeedsName(false);
                }}
              />
            )}
            <Field theme={theme} testID="kaw-git-token" label="Token" secureTextEntry defaultValue="" onChangeText={setKey} {...(github ? {} : { hint: forgejoHelp })} />
            {needsName && !github ? (
              <>
                <Note theme={theme} tone="normal" testID="kaw-git-needs-name">
                  This server also needs your user name. Its repositories can't be searched here; paste their address in New project.
                </Note>
                <Field theme={theme} testID="kaw-git-username" label="User name" autoFocus onChangeText={setUsername} />
              </>
            ) : null}
            {error ? (
              <Note theme={theme} tone="danger" testID="kaw-dialog-error">
                {message(error)}
              </Note>
            ) : null}
            <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
              <Button wide testID="kaw-cancel" label="Cancel" onPress={onClose} />
              <Button wide testID="kaw-confirm" kind="primary" label={busy ? "Checking…" : "Add"} disabled={busy || !ready} onPress={add} />
            </View>
          </>
        )}
      </Modal.Content>
    </Modal>
  );
}
