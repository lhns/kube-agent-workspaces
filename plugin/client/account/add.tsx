// Adding an account: the vendor, what is pasted, a name. What is pasted is kept in this dialog
// only, and goes with it. A subscription can be signed in to instead, where that is set up.
import { Modal, SettingsCard, SettingsSelect, TextInput } from "@getpaseo/plugin/client/ui";
import { useState } from "react";
import { Text, View } from "react-native";
import type { Accounts, TestResult, Workspace } from "../api";
import { Button, inputStyle, Note, useAction, type Theme } from "../controls";
import { api } from "../data";
import { Field } from "../dialogs";
import { store } from "../open";
import { Added } from "./added";
import { useRefreshAccounts } from "./data";
import { defaultName, firstVendor, pendingSignIn, type PendingSignIn } from "./model";
import { AccountSignIn } from "./sign-in";

export function AddAccountDialog({
  theme,
  accounts,
  agent,
  sandbox,
  at,
  onClose,
}: {
  theme: Theme;
  accounts: Accounts;
  // The agent it was asked for at, whose vendor is offered first.
  agent?: string | undefined;
  // The sandbox whose chat asked for it.
  sandbox?: Workspace | undefined;
  // Where this dialog is, so that a sign-in comes back to it (model.ts).
  at: string;
  onClose(): void;
}) {
  const refresh = useRefreshAccounts();
  const { busy, error, run } = useAction();
  const [chosen, setChosen] = useState(() => firstVendor(accounts.providers, agent)?.id ?? "");
  const [key, setKey] = useState("");
  const [name, setName] = useState<string | null>(null);
  const [tested, setTested] = useState<TestResult | null>(null);
  const [added, setAdded] = useState<string | null>(null);
  const [pasting, setPasting] = useState(false);
  // One left under way here is taken up again.
  const [signingIn, setSigningIn] = useState<PendingSignIn | undefined>(() => {
    const left = pendingSignIn(store(), at);
    return left && !left.account ? left : undefined;
  });
  const vendor = accounts.providers.find((v) => v.id === chosen);
  const label = name ?? (vendor ? defaultName(vendor, accounts.accounts) : "");
  const ready = Boolean(vendor && key.trim() && label.trim());
  const subscription = vendor?.id === "claude";
  const signsIn = Boolean(vendor && accounts.signIn?.includes(vendor.id)) && !pasting;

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

  if (signingIn) {
    return <AccountSignIn theme={theme} pending={signingIn} sandbox={sandbox} onClose={onClose} />;
  }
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
        {signsIn ? (
          <>
            <Field theme={theme} testID="kaw-account-name" label="Name" value={label} onChangeText={setName} />
            <Note theme={theme}>You sign in on Claude's page and copy a code back here. All your sandboxes can then use your subscription.</Note>
            <Button
              theme={theme}
              testID="kaw-sign-in"
              kind="primary"
              label="Sign in with Claude"
              disabled={!vendor || !label.trim()}
              onPress={() => setSigningIn({ at, provider: chosen, label: label.trim() })}
            />
            <Button theme={theme} testID="kaw-paste" label="Paste a token instead" onPress={() => setPasting(true)} />
            <Button theme={theme} testID="kaw-cancel" label="Cancel" onPress={onClose} />
          </>
        ) : (
          <>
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
          </>
        )}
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
