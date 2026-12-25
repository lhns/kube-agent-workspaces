// The user's accounts: what they are, what they cost, and everything that can be changed.
import type { PluginScreenProps } from "@getpaseo/plugin/client";
import { Loading, Modal, ScrollView, SettingsCard, SettingsSwitch } from "@getpaseo/plugin/client/ui";
import { useState } from "react";
import { Text, View } from "react-native";
import type { Account, Accounts, TestResult, Vendor } from "../api";
import { Button, message, Note, useAction, type Theme } from "../controls";
import { api } from "../data";
import { Dialog, Field } from "../dialogs";
import { toggle } from "../model";
import { store } from "../open";
import { AddAccountDialog, PasteHint } from "./add";
import { useAccounts, useRefreshAccounts, useRestarting } from "./data";
import { agentList, agentNames, pendingSignIn, spentText, type PendingSignIn } from "./model";
import { RestartNotice } from "./restart";
import { AccountSignIn } from "./sign-in";

type What = "rename" | "models" | "agents" | "key" | "delete";
type Asked = { what: What; account: Account } | { what: "add" } | { what: "sign-in"; pending: PendingSignIn } | { what: "restart"; name: string } | null;

const here = "accounts";

// The dialog of a sign-in that was under way when the page went.
function leftOpen(): Asked {
  const pending = pendingSignIn(store(), here);
  if (!pending) return null;
  return pending.account ? { what: "sign-in", pending } : { what: "add" };
}

export function AccountsScreen({ theme, layout }: PluginScreenProps) {
  const page = { flex: 1, backgroundColor: theme.colors.surface0 };
  if (layout.platform !== "web") {
    return (
      <View style={[page, { padding: 16 }]}>
        <Note theme={theme}>Open Paseo in your web browser to manage your accounts.</Note>
      </View>
    );
  }
  return (
    <ScrollView style={page} contentContainerStyle={{ padding: layout.compact ? 12 : 24, alignItems: "center" }} testID="kaw-accounts-screen">
      <View style={{ width: "100%", maxWidth: 720, gap: 16 }}>
        <List theme={theme} />
      </View>
    </ScrollView>
  );
}

function List({ theme }: { theme: Theme }) {
  const [asked, setAsked] = useState<Asked>(leftOpen);
  const found = useAccounts();
  const close = () => setAsked(null);
  if (!found.data) {
    if (found.isPending) return <Loading />;
    return (
      <View style={{ gap: 12, alignItems: "flex-start" }}>
        <Note theme={theme} tone="danger" testID="kaw-error">
          {message(found.error)}
        </Note>
        <Button theme={theme} testID="kaw-retry" label="Try again" onPress={() => void found.refetch()} />
      </View>
    );
  }
  const data = found.data;
  if (!data.enabled) return <Note theme={theme}>Accounts aren't switched on here.</Note>;
  const add = <Button theme={theme} testID="kaw-add-account" kind="primary" label="Add account" onPress={() => setAsked({ what: "add" })} />;
  return (
    <>
      {data.accounts.length === 0 ? (
        <View testID="kaw-no-accounts" style={{ alignItems: "center", gap: 12, paddingVertical: 48 }}>
          <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.lg ?? 16, fontWeight: "600" }}>Add your first account</Text>
          <Note theme={theme} center>
            A subscription or API key, used by all your sandboxes. They never see it.
          </Note>
          {add}
        </View>
      ) : (
        <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 12 }}>
          <View style={{ flexShrink: 1, flexBasis: 260, flexGrow: 1 }}>
            <Note theme={theme}>Subscriptions and API keys that all your sandboxes use. They never see them.</Note>
          </View>
          {add}
        </View>
      )}
      {data.restartNeeded.length ? (
        <SettingsCard testID="kaw-restart-needed">
          {data.restartNeeded.map((name) => (
            <RestartRow key={name} theme={theme} name={name} onRestart={() => setAsked({ what: "restart", name })} />
          ))}
        </SettingsCard>
      ) : null}
      {data.accounts.map((account) => (
        <Card
          key={account.id}
          theme={theme}
          account={account}
          vendor={data.providers.find((v) => v.id === account.provider)}
          ask={(what) => setAsked({ what, account })}
          signIn={
            data.signIn?.includes(account.provider)
              ? () => setAsked({ what: "sign-in", pending: { at: here, provider: account.provider, label: account.label, account: account.id } })
              : undefined
          }
        />
      ))}
      {asked?.what === "add" ? <AddAccountDialog theme={theme} accounts={data} at={here} onClose={close} /> : null}
      {asked?.what === "sign-in" ? <AccountSignIn theme={theme} pending={asked.pending} onClose={close} /> : null}
      {asked?.what === "restart" ? (
        <Modal title={`Restart ${asked.name}?`} open onOpenChange={(open) => !open && close()}>
          <Modal.Content>
            <RestartNotice theme={theme} name={asked.name} onClose={close} />
          </Modal.Content>
        </Modal>
      ) : null}
      {asked && "account" in asked ? <Change theme={theme} data={data} asked={asked} onClose={close} /> : null}
    </>
  );
}

function RestartRow({ theme, name, onRestart }: { theme: Theme; name: string; onRestart(): void }) {
  const state = useRestarting(name);
  return (
    <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 8, padding: 16 }}>
      <View style={{ flexShrink: 1, flexBasis: 220, flexGrow: 1 }}>
        <Note theme={theme} tone="normal">
          {`${name} gets your latest account changes after a restart.`}
        </Note>
      </View>
      <Button theme={theme} testID={`kaw-restart-${name}`} label={state ? "Restarting…" : "Restart"} disabled={Boolean(state)} onPress={onRestart} />
    </View>
  );
}

const stateText = { Pending: "Being set up…", Ready: "Ready", Failed: "Problem" };

function Card({ theme, account, vendor, ask, signIn }: { theme: Theme; account: Account; vendor: Vendor | undefined; ask(what: What): void; signIn: (() => void) | undefined }) {
  const { busy, error, run } = useAction();
  const [tested, setTested] = useState<TestResult | null>(null);
  const [more, setMore] = useState(false);
  const id = (what: string) => `kaw-${what}-${account.id}`;
  const vendorName = vendor?.label ?? account.provider;
  // After a refused test, signing in again is offered beside it.
  const refused = Boolean(signIn && tested?.result === "refused");
  const signInAgain = () => {
    // What the old token was told doesn't hold for the new one.
    setTested(null);
    signIn?.();
  };
  const color = { Pending: theme.colors.statusWarning, Ready: theme.colors.statusSuccess, Failed: theme.colors.statusDanger }[account.phase];
  return (
    <SettingsCard testID={id("account")}>
      <View style={{ padding: 16, gap: 8 }}>
        <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 8 }}>
          <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.lg ?? 16, fontWeight: "600", flexShrink: 1 }}>{account.label}</Text>
          <Text testID={id("state")} style={{ color, fontSize: theme.fontSize?.base ?? 14, fontWeight: "500" }}>
            {stateText[account.phase]}
          </Text>
        </View>
        <Note theme={theme}>{vendorName}</Note>
        {account.message ? (
          <Note theme={theme} tone={account.phase === "Failed" ? "danger" : "muted"} testID={id("message")}>
            {account.message}
          </Note>
        ) : null}
        <Note theme={theme} tone="normal" testID={id("cost")}>
          {spentText(account, vendorName)}
        </Note>
        <Note theme={theme} testID={id("models")}>{`Models: ${account.models.join(", ")}`}</Note>
        <Note theme={theme} testID={id("agents")}>
          {account.harnesses.length ? `Offered in: ${agentList(account.harnesses)}` : "Not offered in any agent"}
        </Note>
        {tested ? (
          <Note theme={theme} tone={tested.result === "ok" ? "normal" : "danger"} testID={id("tested")}>
            {tested.message}
          </Note>
        ) : null}
        {refused ? (
          <View style={{ alignItems: "flex-start" }}>
            <Button theme={theme} testID={id("sign-in-refused")} kind="primary" label="Sign in again" onPress={signInAgain} />
          </View>
        ) : null}
        {error ? (
          <Note theme={theme} tone="danger" testID={id("error")}>
            {error}
          </Note>
        ) : null}
        <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8, marginTop: 4 }}>
          <Button theme={theme} testID={id("rename")} label="Rename" onPress={() => ask("rename")} />
          <Button theme={theme} testID={id("edit-models")} label="Models" onPress={() => ask("models")} />
          <Button theme={theme} testID={id("edit-agents")} label="Agents" onPress={() => ask("agents")} />
          {signIn && !refused ? <Button theme={theme} testID={id("sign-in")} label="Sign in again" onPress={signInAgain} /> : null}
          <Button theme={theme} testID={id("more")} label={more ? "Less" : "More"} onPress={() => setMore(!more)} />
        </View>
        {more ? (
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
            <Button theme={theme} testID={id("key")} label="Replace key" onPress={() => ask("key")} />
            <Button
              theme={theme}
              testID={id("test")}
              label={busy ? "Testing…" : "Test"}
              disabled={busy}
              onPress={() =>
                run(async () => {
                  setTested(null);
                  setTested(await api.testAccount({ id: account.id }));
                })
              }
            />
            <Button theme={theme} testID={id("delete")} kind="danger" label="Delete" onPress={() => ask("delete")} />
          </View>
        ) : null}
      </View>
    </SettingsCard>
  );
}

function Change({ theme, data, asked, onClose }: { theme: Theme; data: Accounts; asked: { what: What; account: Account }; onClose(): void }) {
  const { what, account } = asked;
  const refresh = useRefreshAccounts();
  const vendor = data.providers.find((v) => v.id === account.provider);
  const [label, setLabel] = useState(account.label);
  const [models, setModels] = useState(account.models);
  const [another, setAnother] = useState("");
  const [agents, setAgents] = useState(account.harnesses);
  const [key, setKey] = useState("");
  // The vendor's suggestions, the account's own, and what was added here.
  const [listed, setListed] = useState(() => [...new Set([...account.models, ...(vendor?.models ?? [])])]);
  const submit = (change: () => Promise<unknown>) => async () => {
    await change();
    await refresh();
  };
  if (what === "rename") {
    return (
      <Dialog theme={theme} title={`Rename ${account.label}`} action="Save" ready={label.trim() !== ""} onSubmit={submit(() => api.changeAccount(account.id, { label: label.trim() }))} onClose={onClose}>
        <Field theme={theme} testID="kaw-account-name" label="Name" value={label} onChangeText={setLabel} autoFocus />
      </Dialog>
    );
  }
  if (what === "models") {
    const typed = another.trim();
    const chosen = typed ? [...new Set([...models, typed])] : models;
    return (
      <Dialog theme={theme} title={`Models of ${account.label}`} action="Save" long ready={chosen.length > 0 && chosen.length <= 10} onSubmit={submit(() => api.changeAccount(account.id, { models: chosen }))} onClose={onClose}>
        <SettingsCard>
          {listed.map((model) => (
            <SettingsSwitch key={model} testID={`kaw-model-${model}`} label={model} value={models.includes(model)} onValueChange={(on) => setModels((list) => (on ? [...list, model] : list.filter((m) => m !== model)))} />
          ))}
        </SettingsCard>
        <Field theme={theme} testID="kaw-another-model" label="Another model" hint={`The name ${vendor?.label ?? "the vendor"} gives it`} value={another} onChangeText={setAnother} />
        <View style={{ alignItems: "flex-start" }}>
          <Button
            theme={theme}
            testID="kaw-add-model"
            label="Add to the list"
            disabled={!typed}
            onPress={() => {
              setListed((list) => [...new Set([...list, typed])]);
              setModels(chosen);
              setAnother("");
            }}
          />
        </View>
        {chosen.length > 10 ? (
          <Note theme={theme} tone="danger">
            An account can have 10 models.
          </Note>
        ) : null}
      </Dialog>
    );
  }
  if (what === "agents") {
    return (
      <Dialog theme={theme} title={`Agents for ${account.label}`} action="Save" onSubmit={submit(() => api.changeAccount(account.id, { harnesses: agents }))} onClose={onClose}>
        <Note theme={theme}>The account is offered in these agents.</Note>
        <SettingsCard>
          {(vendor?.harnesses ?? account.harnesses).map((agent) => (
            <SettingsSwitch key={agent} testID={`kaw-agent-${agent}`} label={agentNames[agent] ?? agent} value={agents.includes(agent)} onValueChange={(on) => setAgents((list) => toggle(list, agent, on))} />
          ))}
        </SettingsCard>
      </Dialog>
    );
  }
  if (what === "key") {
    return (
      <Dialog theme={theme} title={`Replace the key of ${account.label}`} action="Replace" ready={key.trim() !== ""} onSubmit={submit(() => api.replaceKey(account.id, key.trim()))} onClose={onClose}>
        <PasteHint theme={theme} subscription={account.provider === "claude"} />
        <Field theme={theme} testID="kaw-key" label={account.provider === "claude" ? "Token" : "API key"} secureTextEntry autoFocus value={key} onChangeText={setKey} />
        <Note theme={theme}>Running sandboxes use it at once.</Note>
      </Dialog>
    );
  }
  return (
    <Dialog theme={theme} title={`Delete ${account.label}?`} action="Delete" kind="danger" onSubmit={submit(() => api.deleteAccount(account.id))} onClose={onClose}>
      <Note theme={theme} tone="normal">
        Its key is removed, and agents can no longer use it. This can't be undone.
      </Note>
    </Dialog>
  );
}
