import { Modal, SettingsCard, SettingsInput, SettingsSelect, SettingsSwitch } from "@getpaseo/plugin/client/ui";
import { useState, type ReactNode } from "react";
import type { PluginScreenProps } from "@getpaseo/plugin/client";
import { View } from "react-native";
import type { Disk, Options, Workspace } from "./api";
import { Button, message, Note, useAction, type Theme } from "./controls";
import { api, useOptions, useRefresh } from "./data";
import { accounts, emptyForm, newWorkspace, sizeText, sizeValue, toggle, type CreateForm } from "./model";
import { signIn } from "./open";

// A dialog that does one thing and closes when the server accepted it.
function Dialog({
  theme,
  title,
  action,
  kind = "primary",
  ready = true,
  onSubmit,
  onClose,
  children,
}: {
  theme: Theme;
  title: string;
  action: string;
  kind?: "primary" | "danger";
  ready?: boolean;
  onSubmit(): Promise<unknown>;
  onClose(): void;
  children: ReactNode;
}) {
  const refresh = useRefresh();
  const { busy, error, run } = useAction();
  const submit = () =>
    run(async () => {
      await onSubmit();
      await refresh();
      onClose();
    });
  return (
    <Modal title={title} open onOpenChange={(open) => !open && onClose()}>
      <Modal.Content>
        {children}
        {error ? (
          <Note theme={theme} tone="danger" testID="kaw-dialog-error">
            {error}
          </Note>
        ) : null}
        <View style={{ flexDirection: "row", justifyContent: "flex-end", flexWrap: "wrap", gap: 8 }}>
          <Button theme={theme} testID="kaw-cancel" label="Cancel" onPress={onClose} />
          <Button theme={theme} testID="kaw-confirm" kind={kind} label={busy ? "Please wait…" : action} disabled={busy || !ready} onPress={submit} />
        </View>
      </Modal.Content>
    </Modal>
  );
}

function Grants({ options, chosen, onChange }: { options: Options; chosen: string[]; onChange(grants: string[]): void }) {
  if (!options.grants.length) return null;
  return (
    <SettingsCard>
      {options.grants.map((grant) => (
        <SettingsSwitch
          key={grant.name}
          testID={`kaw-grant-${grant.name}`}
          label={grant.name}
          hint={`Can reach ${grant.hosts.join(", ")}`}
          value={chosen.includes(grant.name)}
          onValueChange={(on) => onChange(toggle(chosen, grant.name, on))}
        />
      ))}
    </SettingsCard>
  );
}

export function CreateDialog({ theme, onClose }: { theme: Theme; onClose(): void }) {
  const options = useOptions();
  const [form, setForm] = useState<CreateForm>(emptyForm);
  const [more, setMore] = useState(false);
  const set = (change: Partial<CreateForm>) => setForm((f) => ({ ...f, ...change }));
  const profiles = options.data?.profiles ?? [];
  const profile = profiles.find((p) => p.name === (form.profile || "default")) ?? profiles[0];
  return (
    <Dialog
      theme={theme}
      title="New workspace"
      action="Create"
      ready={form.name.trim() !== ""}
      onSubmit={() => api.create(newWorkspace({ ...form, profile: profile?.name ?? "" }))}
      onClose={onClose}
    >
      <SettingsCard>
        <SettingsInput testID="kaw-name" label="Name" hint="Lower-case letters, numbers and dashes" placeholder="my-project" onChangeText={(name) => set({ name })} />
        <SettingsInput testID="kaw-url" label="Repository (optional)" hint="Its code is copied into the workspace" placeholder="https://github.com/you/project" onChangeText={(url) => set({ url })} />
        <SettingsInput testID="kaw-ref" label="Branch (optional)" placeholder="main" onChangeText={(ref) => set({ ref })} />
      </SettingsCard>
      <View style={{ alignItems: "flex-start" }}>
        <Button theme={theme} testID="kaw-more" label={more ? "Fewer options" : "More options"} onPress={() => setMore(!more)} />
      </View>
      {more && options.error ? (
        <Note theme={theme} tone="danger">
          {message(options.error)}
        </Note>
      ) : null}
      {more && options.data ? (
        <>
          <SettingsCard>
            {profiles.length > 1 && profile ? (
              <SettingsSelect
                testID="kaw-profile"
                label="Type"
                value={profile.name}
                options={profiles.map((p) => ({ label: p.name, value: p.name }))}
                onValueChange={(name) => set({ profile: name })}
              />
            ) : null}
            <SettingsInput
              testID="kaw-storage"
              label="Disk space in GB"
              initialValue={form.storage}
              placeholder={profile ? sizeText(profile.storage) : ""}
              onChangeText={(storage) => set({ storage })}
            />
          </SettingsCard>
          <Grants options={options.data} chosen={form.grants} onChange={(grants) => set({ grants })} />
        </>
      ) : null}
    </Dialog>
  );
}

export function AccessDialog({ theme, workspace, options, onClose }: { theme: Theme; workspace: Workspace; options: Options; onClose(): void }) {
  const [grants, setGrants] = useState(workspace.grants);
  return (
    <Dialog theme={theme} title={`Access of ${workspace.name}`} action="Save" onSubmit={() => api.patch(workspace.name, { grants })} onClose={onClose}>
      <Note theme={theme}>Extra services this workspace may use.</Note>
      <Grants options={options} chosen={grants} onChange={setGrants} />
    </Dialog>
  );
}

export function DiskDialog({ theme, workspace, onClose }: { theme: Theme; workspace: Workspace; onClose(): void }) {
  const [storage, setStorage] = useState("");
  return (
    <Dialog
      theme={theme}
      title={`Disk space of ${workspace.name}`}
      action="Enlarge"
      ready={storage.trim() !== ""}
      onSubmit={() => api.patch(workspace.name, { storage: sizeValue(storage) })}
      onClose={onClose}
    >
      <Note theme={theme}>{`It has ${sizeText(workspace.storage)} now. Disk space can be added, but not taken away again.`}</Note>
      <SettingsCard>
        <SettingsInput testID="kaw-new-storage" label="New size in GB" onChangeText={setStorage} />
      </SettingsCard>
    </Dialog>
  );
}

export function StopDialog({ theme, workspace, onClose }: { theme: Theme; workspace: Workspace; onClose(): void }) {
  return (
    <Dialog theme={theme} title={`Stop ${workspace.name}?`} action="Stop" onSubmit={() => api.patch(workspace.name, { powerState: "Off" })} onClose={onClose}>
      <Note theme={theme} tone="normal">
        Agents that are running in it end. Your files stay, and you can start it again.
      </Note>
    </Dialog>
  );
}

export function DeleteDialog({ theme, workspace, onClose }: { theme: Theme; workspace: Workspace; onClose(): void }) {
  const refresh = useRefresh();
  const remove = async () => {
    await api.remove(workspace.name);
    // Its disk is listed a moment after the workspace is gone.
    setTimeout(() => void refresh(), 3000);
  };
  return (
    <Dialog theme={theme} title={`Delete ${workspace.name}?`} action="Delete" kind="danger" onSubmit={remove} onClose={onClose}>
      <Note theme={theme} tone="normal">
        The workspace is removed and its agents end.
      </Note>
      <Note theme={theme} tone="normal">
        {`The disk with your files is kept. Until you delete it under "Kept disks", the name "${workspace.name}" can't be used again.`}
      </Note>
    </Dialog>
  );
}

export function DeleteKeptDialog({ theme, disk, onDeleted, onClose }: { theme: Theme; disk: Disk; onDeleted(): void; onClose(): void }) {
  const [typed, setTyped] = useState("");
  const remove = async () => {
    await api.deleteDisk(disk.name);
    onDeleted();
  };
  return (
    <Dialog
      theme={theme}
      title={`Delete the disk of ${disk.name}?`}
      action="Delete"
      kind="danger"
      ready={typed.trim() === disk.name}
      onSubmit={remove}
      onClose={onClose}
    >
      <Note theme={theme} tone="normal">
        Its files are gone for good. Nobody can bring them back.
      </Note>
      <Note theme={theme} tone="normal">
        {`The name "${disk.name}" is free again afterwards.`}
      </Note>
      <SettingsCard>
        <SettingsInput testID="kaw-confirm-name" label={`Type ${disk.name} to confirm`} onChangeText={setTyped} />
      </SettingsCard>
    </Dialog>
  );
}

export function AccountsDialog({
  theme,
  workspace,
  navigation,
  onClose,
}: {
  theme: Theme;
  workspace: Workspace;
  navigation: NonNullable<PluginScreenProps["navigation"]>;
  onClose(): void;
}) {
  const { busy, error, run } = useAction();
  return (
    <Modal title={`Accounts of ${workspace.name}`} open onOpenChange={(open) => !open && onClose()}>
      <Modal.Content>
        {accounts.map((account) => (
          <SettingsCard key={account.id}>
            <View style={{ padding: 16, gap: 12, flexDirection: "row", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between" }}>
              <View style={{ flexGrow: 1, flexShrink: 1, flexBasis: 240, gap: 4 }}>
                <Note theme={theme} tone="normal">
                  {account.name}
                </Note>
                <Note theme={theme}>
                  {`Your ${account.name} account is used only in this workspace, an agent working in it could read the login, and a subscription is not counted under model costs.`}
                </Note>
              </View>
              <Button
                theme={theme}
                testID={`kaw-signin-${account.id}`}
                label="Sign in"
                disabled={busy}
                onPress={() =>
                  run(async () => {
                    await signIn(workspace, account, navigation);
                    onClose();
                  })
                }
              />
            </View>
          </SettingsCard>
        ))}
        {error ? (
          <Note theme={theme} tone="danger" testID="kaw-dialog-error">
            {error}
          </Note>
        ) : null}
        <View style={{ flexDirection: "row", justifyContent: "flex-end" }}>
          <Button theme={theme} testID="kaw-cancel" label="Close" onPress={onClose} />
        </View>
      </Modal.Content>
    </Modal>
  );
}
