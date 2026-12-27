// Ours: the Accounts page (spec A1, A2, A4 to A7): what the accounts are, what they cost, and
// everything that can be changed.
import { useState, useSyncExternalStore } from "react";

import { SettingsPageContainer, SettingsSection } from "../components/settings/settingsLayout";
import { Badge } from "../components/ui/badge";
import { Button } from "../components/ui/button";
import { AddAccountDialog, ChangeAccountDialog, HERE, type What } from "./AccountDialogs";
import { api } from "./api";
import { GitAccounts } from "./GitAccounts";
import { agentList, pendingSignIn, restarter, spentText, type PendingSignIn } from "./rules/client/account/model";
import { vendorName } from "./rules/client/account/vendors";
import type { Account, TestResult, Vendor } from "./rules/client/api";
import { SignIn } from "./SignIn";
import { problem, Text, useAction, useLoad } from "./ui";

const restart = restarter(api, (ms) => new Promise((resolve) => setTimeout(resolve, ms)));

type Asked = { what: What; account: Account } | { what: "add" } | { what: "sign-in"; pending: PendingSignIn } | null;

// The dialog of a sign-in that was under way when the page went.
function leftOpen(): Asked {
  const pending = pendingSignIn(localStorage, HERE);
  if (!pending) return null;
  return pending.account ? { what: "sign-in", pending } : { what: "add" };
}

async function load() {
  const accounts = await api.accounts();
  // Without them only "Used by …" is missing.
  return { accounts, sandboxes: await api.workspaces().catch(() => []) };
}

export function AccountsPage() {
  const [asked, setAsked] = useState<Asked>(leftOpen);
  const found = useLoad(load, (data) => (data?.accounts.accounts.some((a) => a.phase === "Pending") || data?.accounts.restartNeeded.length ? 3000 : 30000));
  const close = () => setAsked(null);
  if (!found.data) {
    return (
      <SettingsPageContainer>
        {found.error ? (
          <div className="flex flex-col items-start gap-3">
            <Text tone="danger" data-testid="kaw-error">{problem(found.error)}</Text>
            <Button size="sm" variant="outline" onClick={found.reload}>
              Try again
            </Button>
          </div>
        ) : (
          <Text>Loading…</Text>
        )}
      </SettingsPageContainer>
    );
  }
  const data = found.data.accounts;
  if (!data.enabled) {
    return (
      <SettingsPageContainer>
        <Text tone="normal">Accounts aren't switched on here.</Text>
      </SettingsPageContainer>
    );
  }
  return (
    <SettingsPageContainer>
      {found.error ? <Text tone="danger" data-testid="kaw-error">{problem(found.error)}</Text> : null}
      <SettingsSection
        title="Model accounts"
        description="Subscriptions and API keys that all your sandboxes use. They never see them."
        headerAction={
          <Button size="sm" onClick={() => setAsked({ what: "add" })}>
            Add account
          </Button>
        }
        variant="plain"
      >
        <div className="space-y-3 px-3 sm:px-4">
          {data.restartNeeded.map((name) => (
            <Restart key={name} name={name} />
          ))}
          {data.accounts.length ? null : <Text tone="normal">No model accounts yet.</Text>}
          <ul className="flex flex-col gap-3">
            {data.accounts.map((account) => (
              <Card
                key={account.id}
                account={account}
                providers={data.providers}
                ask={(what) => setAsked({ what, account })}
                signIn={
                  data.signIn?.includes(account.provider)
                    ? () => setAsked({ what: "sign-in", pending: { at: HERE, provider: account.provider, label: account.label, account: account.id } })
                    : undefined
                }
              />
            ))}
          </ul>
        </div>
      </SettingsSection>
      {data.git ? <GitAccounts git={data.git} sandboxes={found.data.sandboxes} onDone={found.reload} /> : null}
      {asked?.what === "add" ? <AddAccountDialog accounts={data} onAdded={found.reload} onClose={close} /> : null}
      {asked?.what === "sign-in" ? <SignIn pending={asked.pending} onSignedIn={found.reload} onClose={close} /> : null}
      {asked && "account" in asked ? (
        <ChangeAccountDialog
          account={asked.account}
          vendor={data.providers.find((v) => v.id === asked.account.provider)}
          what={asked.what}
          onDone={found.reload}
          onClose={close}
        />
      ) : null}
    </SettingsPageContainer>
  );
}

// A running sandbox from an older image gets the accounts at its next start.
function Restart({ name }: { name: string }) {
  const state = useSyncExternalStore(restart.subscribe, () => restart.state(name));
  const { error, run } = useAction();
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border p-4">
      <div className="min-w-0 flex-1 basis-52">
        <Text tone="normal">{`${name} gets your latest account changes after a restart.`}</Text>
        <Text>Agents that are running in it end.</Text>
        {error ? <Text tone="danger">{error}</Text> : null}
      </div>
      <Button size="sm" variant="outline" disabled={Boolean(state)} onClick={() => void run(() => restart.run(name))}>
        {state ? "Restarting…" : "Restart"}
      </Button>
    </div>
  );
}

const stateText = { Pending: "Being set up…", Ready: "Ready", Failed: "Problem" };

function Card({ account, providers, ask, signIn }: { account: Account; providers: Vendor[]; ask(what: What): void; signIn: (() => void) | undefined }) {
  const { busy, error, run } = useAction();
  const [tested, setTested] = useState<TestResult | null>(null);
  const vendor = providers.find((v) => v.id === account.provider);
  const spent = spentText(account, vendor?.label ?? account.provider);
  const variant = account.phase === "Failed" ? "error" : account.phase === "Ready" ? "success" : "secondary";
  const signInAgain = () => {
    // What the old token was told doesn't hold for the new one.
    setTested(null);
    signIn?.();
  };
  const token = account.provider === "claude";
  return (
    <li className="space-y-2 rounded-xl border p-4" data-account={account.label}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="wrap-anywhere min-w-0 font-semibold text-sm">{account.label}</h3>
        <Badge variant={variant} size="sm">
          {stateText[account.phase]}
        </Badge>
      </div>
      {/* "Claude · Subscription". */}
      <Text>{vendorName(providers, account.provider)}</Text>
      {account.message ? <Text tone={account.phase === "Failed" ? "danger" : "muted"}>{account.message}</Text> : null}
      <Text tone="normal" data-testid="kaw-cost">{spent.text}</Text>
      {spent.note ? <Text>{spent.note}</Text> : null}
      <Text>{`Models: ${account.models.join(", ")}`}</Text>
      <Text>{account.harnesses.length ? `Offered in: ${agentList(account.harnesses)}` : "Not offered in any agent"}</Text>
      {tested ? <Text tone={tested.result === "ok" ? "normal" : "danger"}>{tested.message}</Text> : null}
      {error ? <Text tone="danger">{error}</Text> : null}
      <div className="flex flex-wrap gap-2 pt-1">
        <Button size="sm" variant="outline" onClick={() => ask("rename")}>
          Rename
        </Button>
        <Button size="sm" variant="outline" onClick={() => ask("models")}>
          Models
        </Button>
        <Button size="sm" variant="outline" onClick={() => ask("agents")}>
          Agents
        </Button>
        {signIn ? (
          <Button size="sm" variant={tested?.result === "refused" ? "default" : "outline"} onClick={signInAgain}>
            Sign in again
          </Button>
        ) : null}
        <Button size="sm" variant="outline" onClick={() => ask("key")}>
          {token ? "Replace token" : "Replace key"}
        </Button>
        <Button
          size="sm"
          variant="outline"
          disabled={busy}
          onClick={() =>
            void run(async () => {
              setTested(null);
              setTested(await api.testAccount({ id: account.id }));
            })
          }
        >
          {busy ? "Testing…" : "Test"}
        </Button>
        <Button size="sm" variant="destructive-outline" onClick={() => ask("delete")}>
          Remove
        </Button>
      </div>
    </li>
  );
}
