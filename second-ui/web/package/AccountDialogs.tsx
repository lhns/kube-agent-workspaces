// Ours: adding and changing accounts, in the words of Paseo's plugin (plugin/client/account/).
import { useState, type ReactNode } from "react";

import { Button } from "../components/ui/button";
import { api } from "./api";
import {
  agentNames,
  defaultName,
  pendingSignIn,
  type PendingSignIn,
} from "./rules/client/account/model";
import { otherKind, vendorChoices } from "./rules/client/account/vendors";
import type { Account, Accounts, TestResult, Vendor } from "./rules/client/api";
import { toggle } from "./rules/client/model";
import { SignIn } from "./SignIn";
import { Ask, Check, Choice, Field, Modal, Text, useAction } from "./ui";

// Where a sign-in to a model account comes back to.
export const HERE = "accounts";

// What to paste into the field below.
function PasteHint({ subscription }: { subscription: boolean }) {
  return (
    <Text tone="normal">
      {subscription ? (
        <>
          Run <code className="font-mono">claude setup-token</code> on your computer and paste the result.
        </>
      ) : (
        "Paste an API key."
      )}
    </Text>
  );
}

export function AddAccountDialog({ accounts, onAdded, onClose }: { accounts: Accounts; onAdded(): void; onClose(): void }) {
  const { busy, error, run } = useAction();
  const choices = vendorChoices(accounts.providers);
  // The provider chosen: a vendor, and its way where it has two.
  const [chosen, setChosen] = useState(() => choices[0]?.ways[0]?.provider.id ?? "");
  const [key, setKey] = useState("");
  const [name, setName] = useState<string | null>(null);
  const [tested, setTested] = useState<TestResult | null>(null);
  const [added, setAdded] = useState<string | null>(null);
  const [pasting, setPasting] = useState(false);
  // One left under way here is taken up again.
  const [signingIn, setSigningIn] = useState<PendingSignIn | undefined>(() => {
    const left = pendingSignIn(localStorage, HERE);
    return left && !left.account ? left : undefined;
  });
  const vendor = accounts.providers.find((v) => v.id === chosen);
  const choice = choices.find((c) => c.ways.some((w) => w.provider.id === chosen));
  const label = name ?? (choice ? defaultName(choice, accounts.accounts) : "");
  const other = otherKind(chosen, key);
  const ready = Boolean(vendor && key.trim() && label.trim() && !other);
  const subscription = vendor?.id === "claude";
  const signsIn = Boolean(vendor && accounts.signIn?.includes(vendor.id)) && !pasting;

  // With `keep`, the field with what was pasted stays, also where signing in comes first.
  const choose = (provider: string, keep = false) => {
    setChosen(provider);
    setPasting(keep);
    setTested(null);
  };
  const test = () =>
    run(async () => {
      setTested(null);
      setTested(await api.testAccount({ provider: chosen, key: key.trim() }));
    });
  const save = () =>
    ready &&
    run(async () => {
      const account = await api.addAccount({ provider: chosen, key: key.trim(), label: label.trim() });
      setKey("");
      setAdded(account.label);
      onAdded();
    });

  if (signingIn) return <SignIn pending={signingIn} onSignedIn={onAdded} onClose={onClose} />;
  if (added !== null) {
    return (
      <Modal title="Account added" onClose={onClose} footer={<Button type="button" onClick={onClose}>Done</Button>}>
        <Text tone="normal">{`${added} was added.`}</Text>
        <Text>Your running sandboxes get it within a few seconds.</Text>
      </Modal>
    );
  }

  const cancel = (
    <Button type="button" variant="outline" onClick={onClose}>
      Cancel
    </Button>
  );
  return (
    <Modal
      title="Add account"
      onClose={onClose}
      onSubmit={() => void (signsIn ? label.trim() && setSigningIn({ at: HERE, provider: chosen, label: label.trim() }) : save())}
      footer={
        signsIn ? (
          <>
            {cancel}
            <Button type="submit" disabled={!label.trim()}>
              Sign in with Claude
            </Button>
          </>
        ) : (
          <>
            {cancel}
            <Button type="button" variant="outline" disabled={busy || !ready} onClick={() => void test()}>
              Test
            </Button>
            <Button type="submit" disabled={busy || !ready}>
              Save
            </Button>
          </>
        )
      }
    >
      <Choice
        label="Vendor"
        value={choice?.id ?? ""}
        options={choices.map((c) => ({ value: c.id, label: c.label }))}
        onChange={(value) => {
          const next = choices.find((c) => c.id === value)?.ways[0]?.provider.id;
          if (!next) return;
          choose(next);
          setKey("");
        }}
      />
      {choice && choice.ways.length > 1 ? (
        <div className="flex gap-2" role="group" aria-label="Way">
          {choice.ways.map((w) => (
            <Button
              key={w.provider.id}
              type="button"
              size="sm"
              variant={w.provider.id === chosen ? "default" : "outline"}
              aria-pressed={w.provider.id === chosen}
              onClick={() => choose(w.provider.id)}
            >
              {w.label}
            </Button>
          ))}
        </div>
      ) : null}
      {signsIn ? (
        <>
          <Field label="Name" value={label} onChange={(e) => setName(e.target.value)} />
          <Text>You sign in on Claude's page and copy a code back here. All your sandboxes can then use your subscription.</Text>
          <Button type="button" variant="ghost" size="sm" onClick={() => setPasting(true)}>
            Paste a token instead
          </Button>
        </>
      ) : (
        <>
          <PasteHint subscription={subscription} />
          {choice && choice.ways.length > 1 && !subscription ? <Text>{`It is billed by use, in ${vendor?.label}'s console.`}</Text> : null}
          <Field
            label={subscription ? "Token" : "API key"}
            type="password"
            autoComplete="off"
            autoFocus
            value={key}
            onChange={(e) => {
              setKey(e.target.value);
              setTested(null);
            }}
          />
          {other ? (
            <div className="space-y-2">
              <Text tone="danger">{other.text}</Text>
              {/* What was pasted stays. */}
              <Button type="button" size="sm" variant="outline" onClick={() => choose(other.provider, true)}>
                {other.button}
              </Button>
            </div>
          ) : null}
          <Field label="Name" value={label} onChange={(e) => setName(e.target.value)} />
          {tested ? <Text tone={tested.result === "ok" ? "normal" : "danger"}>{tested.message}</Text> : null}
          {error ? <Text tone="danger" data-testid="kaw-dialog-error">{error}</Text> : null}
          <Text>A test sends one tiny request, which is billed like any other.</Text>
        </>
      )}
    </Modal>
  );
}

export type What = "rename" | "models" | "agents" | "key" | "delete";

export function ChangeAccountDialog({ account, vendor, what, onDone, onClose }: {
  account: Account;
  vendor: Vendor | undefined;
  what: What;
  onDone(): void;
  onClose(): void;
}) {
  const [label, setLabel] = useState(account.label);
  const [models, setModels] = useState(account.models);
  const [another, setAnother] = useState("");
  const [agents, setAgents] = useState(account.harnesses);
  const [key, setKey] = useState("");
  // The vendor's suggestions, the account's own, and what was added here.
  const [listed, setListed] = useState(() => [...new Set([...account.models, ...(vendor?.models ?? [])])]);
  const closing = { onClose, onDone };
  const token = account.provider === "claude";
  const ask = (title: string, action: string, onSubmit: () => Promise<unknown>, children: ReactNode, ready = true) => (
    <Ask title={title} action={action} ready={ready} onSubmit={onSubmit} {...closing}>
      {children}
    </Ask>
  );
  if (what === "rename") {
    return ask(
      `Rename ${account.label}`,
      "Save",
      () => api.changeAccount(account.id, { label: label.trim() }),
      <Field label="Name" value={label} onChange={(e) => setLabel(e.target.value)} autoFocus />,
      label.trim() !== "",
    );
  }
  if (what === "models") {
    const typed = another.trim();
    const chosen = typed ? [...new Set([...models, typed])] : models;
    return ask(
      `Models of ${account.label}`,
      "Save",
      () => api.changeAccount(account.id, { models: chosen }),
      <>
        {listed.map((model) => (
          <Check key={model} label={model} checked={models.includes(model)} onChange={(on) => setModels((list) => (on ? [...list, model] : list.filter((m) => m !== model)))} />
        ))}
        <Field label="Another model" hint={`The name ${vendor?.label ?? "the vendor"} gives it`} value={another} onChange={(e) => setAnother(e.target.value)} />
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={!typed}
          onClick={() => {
            setListed((list) => [...new Set([...list, typed])]);
            setModels(chosen);
            setAnother("");
          }}
        >
          Add to the list
        </Button>
        {chosen.length > 10 ? <Text tone="danger">An account can have 10 models.</Text> : null}
      </>,
      chosen.length > 0 && chosen.length <= 10,
    );
  }
  if (what === "agents") {
    return ask(
      `Agents for ${account.label}`,
      "Save",
      () => api.changeAccount(account.id, { harnesses: agents }),
      <>
        <Text>The account is offered in these agents.</Text>
        {(vendor?.harnesses ?? account.harnesses).map((agent) => (
          <Check key={agent} label={agentNames[agent] ?? agent} checked={agents.includes(agent)} onChange={(on) => setAgents((list) => toggle(list, agent, on))} />
        ))}
      </>,
    );
  }
  if (what === "key") {
    return ask(
      `Replace the ${token ? "token" : "key"} of ${account.label}`,
      "Replace",
      () => api.replaceKey(account.id, key.trim()),
      <>
        <PasteHint subscription={token} />
        <Field label={token ? "Token" : "API key"} type="password" autoComplete="off" autoFocus value={key} onChange={(e) => setKey(e.target.value)} />
        <Text>Running sandboxes use it at once.</Text>
      </>,
      key.trim() !== "",
    );
  }
  return (
    <Ask title={`Remove ${account.label}?`} action="Remove" danger onSubmit={() => api.deleteAccount(account.id)} {...closing}>
      <Text tone="normal">Its key is removed, and agents can no longer use it. This can't be undone.</Text>
    </Ask>
  );
}
