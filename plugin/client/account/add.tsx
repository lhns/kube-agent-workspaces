// Adding an account: the vendor, what is pasted, a name. What is pasted is kept in this dialog
// only, and goes with it.
import { Modal, SettingsCard, SettingsSelect, TextInput } from "@getpaseo/plugin/client/ui";
import { useEffect, useState } from "react";
import { Text, View } from "react-native";
import type { Accounts, TestResult, Workspace } from "../api";
import { Button, inputStyle, Note, useAction, type Theme } from "../controls";
import { api } from "../data";
import { Field } from "../dialogs";
import { useAccounts, useRefreshAccounts } from "./data";
import { defaultName, firstVendor } from "./model";
import { RestartNotice } from "./restart";

export function AddAccountDialog({
  theme,
  accounts,
  agent,
  sandbox,
  onClose,
}: {
  theme: Theme;
  accounts: Accounts;
  // The agent it was asked for at, whose vendor is offered first.
  agent?: string | undefined;
  // The sandbox whose chat asked for it.
  sandbox?: Workspace | undefined;
  onClose(): void;
}) {
  const refresh = useRefreshAccounts();
  const { busy, error, run } = useAction();
  const [chosen, setChosen] = useState(() => firstVendor(accounts.providers, agent)?.id ?? "");
  const [key, setKey] = useState("");
  const [name, setName] = useState<string | null>(null);
  const [tested, setTested] = useState<TestResult | null>(null);
  const [added, setAdded] = useState<string | null>(null);
  const vendor = accounts.providers.find((v) => v.id === chosen);
  const label = name ?? (vendor ? defaultName(vendor, accounts.accounts) : "");
  const ready = Boolean(vendor && key.trim() && label.trim());
  const subscription = vendor?.id === "claude";

  const test = () =>
    run(async () => {
      setTested(null);
      setTested(await api.testAccount({ provider: chosen, key: key.trim() }));
    });
  const save = () =>
    run(async () => {
      const account = await api.addAccount({ provider: chosen, key: key.trim(), label: label.trim() });
      setKey("");
      setAdded(account.label);
      await refresh();
    });

  if (added !== null) {
    return (
      <Added theme={theme} label={added} sandbox={sandbox} onClose={onClose} />
    );
  }
  return (
    <Modal title="Add account" open onOpenChange={(open) => !open && onClose()}>
      <Modal.Content>
        <SettingsCard>
          <SettingsSelect
            testID="kaw-vendor"
            label="Vendor"
            value={chosen}
            options={accounts.providers.map((v) => ({ label: v.label, value: v.id }))}
            onValueChange={(value) => {
              setChosen(value);
              setTested(null);
            }}
          />
        </SettingsCard>
        <View testID="kaw-key" style={{ gap: 8 }}>
          <PasteHint theme={theme} subscription={subscription} />
          <TextInput
            accessibilityLabel={subscription ? "Token" : "API key"}
            secureTextEntry
            autoCapitalize="none"
            autoCorrect={false}
            autoFocus
            value={key}
            onChangeText={(value) => {
              setKey(value);
              setTested(null);
            }}
            onSubmitEditing={() => ready && !busy && save()}
            style={inputStyle(theme)}
          />
        </View>
        <Field theme={theme} testID="kaw-account-name" label="Name" value={label} onChangeText={setName} />
        {tested ? (
          <Note theme={theme} tone={tested.result === "ok" ? "normal" : "danger"} testID="kaw-tested">
            {tested.message}
          </Note>
        ) : null}
        {error ? (
          <Note theme={theme} tone="danger" testID="kaw-dialog-error">
            {error}
          </Note>
        ) : null}
        <Note theme={theme}>A test sends one tiny request, which is billed like any other.</Note>
        <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
          <Button theme={theme} wide testID="kaw-cancel" label="Cancel" onPress={onClose} />
          <Button theme={theme} wide testID="kaw-test" label="Test" disabled={busy || !ready} onPress={test} />
          <Button theme={theme} wide testID="kaw-confirm" kind="primary" label="Save" disabled={busy || !ready} onPress={save} />
        </View>
      </Modal.Content>
    </Modal>
  );
}

// What to paste into the field below.
export function PasteHint({ theme, subscription }: { theme: Theme; subscription: boolean }) {
  return (
    <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.base ?? 14, lineHeight: 20 }}>
      {subscription ? (
        <>
          Run <Text style={{ fontFamily: "monospace" }}>claude setup-token</Text> on your computer and paste the result.
        </>
      ) : (
        "Paste an API key."
      )}
    </Text>
  );
}

// After saving: the sandboxes that run get it at their next start.
function Added({ theme, label, sandbox, onClose }: { theme: Theme; label: string; sandbox: Workspace | undefined; onClose(): void }) {
  // The server notices a moment after the account was added.
  const [waited, setWaited] = useState(false);
  const accounts = useAccounts(true, !waited);
  const needed = Boolean(sandbox && accounts.data?.restartNeeded.includes(sandbox.name));
  const [asked, setAsked] = useState(false);
  useEffect(() => {
    const timer = setTimeout(() => setWaited(true), 12000);
    return () => clearTimeout(timer);
  }, []);
  useEffect(() => {
    if (needed) setAsked(true);
  }, [needed]);
  return (
    <Modal title="Account added" open onOpenChange={(open) => !open && onClose()}>
      <Modal.Content>
        <Note theme={theme} tone="normal" testID="kaw-added">
          {`${label} was added.`}
        </Note>
        {sandbox && asked ? (
          <RestartNotice theme={theme} name={sandbox.name} onClose={onClose} />
        ) : (
          <>
            <Note theme={theme}>
              {sandbox && !waited ? "Checking whether this sandbox needs a restart…" : "Sandboxes that are running get it after a restart."}
            </Note>
            <View style={{ flexDirection: "row", justifyContent: "flex-end" }}>
              <Button theme={theme} testID="kaw-added-done" kind="primary" label="Done" onPress={onClose} />
            </View>
          </>
        )}
      </Modal.Content>
    </Modal>
  );
}
