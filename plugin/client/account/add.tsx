// Adding an account: the vendor, what is pasted, a name. What is pasted is kept in this dialog
// only, and goes with it. A subscription can be signed in to instead, where that is set up.
import { Modal, SettingsCard, SettingsSelect, TextInput } from "@getpaseo/plugin/client/ui";
import { useState } from "react";
import { Text, View } from "react-native";
import type { Accounts, TestResult, Workspace } from "../api";
import { Button, inputStyle, Note, Segmented, useAction, type Theme } from "../controls";
import { api } from "../data";
import { Field } from "../dialogs";
import { store } from "../open";
import { Added } from "./added";
import { useRefreshAccounts } from "./data";
import { defaultName, firstVendor, vendorsFor, pendingSignIn, type PendingSignIn } from "./model";
import { AccountSignIn } from "./sign-in";
import { otherKind, vendorChoices } from "./vendors";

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
  const offered = vendorsFor(accounts.providers, agent);
  const choices = vendorChoices(offered);
  // The provider chosen: a vendor, and its way where it has two.
  const [chosen, setChosen] = useState(() => firstVendor(offered, agent)?.id ?? "");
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
            value={choice?.id ?? ""}
            options={choices.map((c) => ({ label: c.label, value: c.id }))}
            onValueChange={(value) => {
              choose(choices.find((c) => c.id === value)!.ways[0]!.provider.id);
              setKey("");
            }}
          />
        </SettingsCard>
        {choice && choice.ways.length > 1 ? (
          <Segmented value={chosen} onValueChange={(id) => choose(id)} options={choice.ways.map((w) => ({ value: w.provider.id, label: w.label, testID: `kaw-way-${w.provider.id}` }))} />
        ) : null}
        {signsIn ? (
          <>
            <Field theme={theme} testID="kaw-account-name" label="Name" value={label} onChangeText={setName} />
            <Note theme={theme}>You sign in on Claude's page and copy a code back here. All your sandboxes can then use your subscription.</Note>
            <Button
              testID="kaw-sign-in"
              kind="primary"
              label="Sign in with Claude"
              disabled={!vendor || !label.trim()}
              onPress={() => setSigningIn({ at, provider: chosen, label: label.trim() })}
            />
            <Button testID="kaw-paste" label="Paste a token instead" onPress={() => setPasting(true)} />
            <Button testID="kaw-cancel" label="Cancel" onPress={onClose} />
          </>
        ) : (
          <>
            <View testID="kaw-key" style={{ gap: 8 }}>
              <PasteHint theme={theme} subscription={subscription} />
              {choice && choice.ways.length > 1 && !subscription ? <Note theme={theme}>{`It is billed by use, in ${vendor?.label}'s console.`}</Note> : null}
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
            {other ? (
              <View style={{ gap: 8, alignItems: "flex-start" }}>
                <Note theme={theme} tone="danger" testID="kaw-other-kind">
                  {other.text}
                </Note>
                {/* What was pasted stays. */}
                <Button testID="kaw-switch-kind" label={other.button} onPress={() => choose(other.provider, true)} />
              </View>
            ) : null}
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
              <Button wide testID="kaw-cancel" label="Cancel" onPress={onClose} />
              <Button wide testID="kaw-test" label="Test" disabled={busy || !ready} onPress={test} />
              <Button wide testID="kaw-confirm" kind="primary" label="Save" disabled={busy || !ready} onPress={save} />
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
