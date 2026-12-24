import { Modal, SettingsCard, SettingsInput, SettingsSelect, SettingsSwitch } from "@getpaseo/plugin/client/ui";
import { useState, type ReactNode } from "react";
import { View } from "react-native";
import type { Disk, Options, Workspace } from "./api";
import { Button, message, Note, useAction, type Theme } from "./controls";
import { api, useOptions, useRefresh } from "./data";
import { derivedName, emptyForm, formName, newWorkspace, repositoryText, signInWarning, sizeText, sizeValue, toggle, unlisted, type Account, type CreateForm } from "./model";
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
  other,
  children,
}: {
  theme: Theme;
  title: string;
  action: string;
  kind?: "primary" | "danger";
  ready?: boolean;
  onSubmit(): Promise<unknown>;
  onClose(): void;
  // A second way out, beside the action.
  other?: { label: string; onSubmit(): Promise<unknown> } | undefined;
  children: ReactNode;
}) {
  const refresh = useRefresh();
  const { busy, error, run } = useAction();
  const submit = (what: () => Promise<unknown>) => () =>
    run(async () => {
      try {
        await what();
      } finally {
        // Also after a refusal, which may mean the list is out of date.
        await refresh();
      }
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
          {other ? <Button theme={theme} testID="kaw-other" label={other.label} disabled={busy} onPress={submit(other.onSubmit)} /> : null}
          <Button theme={theme} testID="kaw-confirm" kind={kind} label={busy ? "Please wait…" : action} disabled={busy || !ready} onPress={submit(onSubmit)} />
        </View>
      </Modal.Content>
    </Modal>
  );
}

function Grants({ options, chosen, onChange }: { options: Options; chosen: string[]; onChange(grants: string[]): void }) {
  // Listed only while on: it can be switched off, not on again.
  const gone = unlisted(options.grants, chosen);
  if (!options.grants.length && !gone.length) return null;
  return (
    <SettingsCard>
      {gone.map((name) => (
        <SettingsSwitch
          key={name}
          testID={`kaw-grant-${name}`}
          label={name}
          hint="No longer offered to you"
          value
          onValueChange={() => onChange(toggle(chosen, name, false))}
        />
      ))}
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

// The types a sandbox can be, and the one chosen.
function useProfile(options: Options | undefined, chosen: string) {
  const profiles = options?.profiles ?? [];
  return { profiles, profile: profiles.find((p) => p.name === (chosen || "default")) ?? profiles[0] };
}

function Type({ profiles, value, onChange }: { profiles: Options["profiles"]; value: string; onChange(name: string): void }) {
  return (
    <SettingsSelect testID="kaw-profile" label="Type" value={value} options={profiles.map((p) => ({ label: p.name, value: p.name }))} onValueChange={onChange} />
  );
}

export function CreateDialog({
  theme,
  disks,
  onCreated,
  onRestore,
  onClose,
}: {
  theme: Theme;
  disks: Disk[];
  onCreated(name: string): void;
  onRestore(disk: Disk): void;
  onClose(): void;
}) {
  const options = useOptions();
  const [form, setForm] = useState<CreateForm>(emptyForm);
  const [more, setMore] = useState(false);
  const set = (change: Partial<CreateForm>) => setForm((f) => ({ ...f, ...change }));
  const { profiles, profile } = useProfile(options.data, form.profile);
  const longest = options.data?.maxNameLength;
  const name = formName(form, longest);
  const derived = derivedName(form.url, longest);
  const kept = disks.find((disk) => disk.name === name);
  return (
    <Dialog
      theme={theme}
      title="New sandbox"
      action="Create"
      ready={name !== "" && !kept}
      onSubmit={async () => {
        const asked = newWorkspace({ ...form, profile: profile?.name ?? "" }, longest);
        await api.create(asked);
        onCreated(asked.name);
      }}
      onClose={onClose}
    >
      <SettingsCard>
        <SettingsInput testID="kaw-url" label="Repository" hint="The sandbox's project: its code is copied in. Leave empty to start without one." placeholder="https://github.com/you/project" onChangeText={(url) => set({ url })} />
        <SettingsInput testID="kaw-ref" label="Branch (optional)" placeholder="main" onChangeText={(ref) => set({ ref })} />
        <SettingsInput
          testID="kaw-name"
          label="Name"
          hint={derived ? "Leave empty to use the name shown" : "Lower-case letters, numbers and dashes"}
          placeholder={derived || "my-project"}
          onChangeText={(name) => set({ name })}
        />
      </SettingsCard>
      {kept ? (
        <View style={{ gap: 8, alignItems: "flex-start" }}>
          <Note theme={theme} tone="normal" testID="kaw-kept-name">
            {`The disk of a deleted sandbox "${kept.name}" is kept. Restore it, or choose another name.`}
          </Note>
          <Button theme={theme} testID="kaw-restore-instead" kind="primary" label="Restore it" onPress={() => onRestore(kept)} />
        </View>
      ) : null}
      {options.data ? <Grants options={options.data} chosen={form.grants} onChange={(grants) => set({ grants })} /> : null}
      <View style={{ alignItems: "flex-start" }}>
        <Button theme={theme} testID="kaw-more" label={more ? "Fewer options" : "More options"} onPress={() => setMore(!more)} />
      </View>
      {more && options.error ? (
        <Note theme={theme} tone="danger">
          {message(options.error)}
        </Note>
      ) : null}
      {more && options.data ? (
        <SettingsCard>
          {profiles.length > 1 && profile ? <Type profiles={profiles} value={profile.name} onChange={(name) => set({ profile: name })} /> : null}
          <SettingsInput
            testID="kaw-storage"
            label="Disk space in GB"
            initialValue={form.storage}
            placeholder={profile ? sizeText(profile.storage) : ""}
            onChangeText={(storage) => set({ storage })}
          />
        </SettingsCard>
      ) : null}
    </Dialog>
  );
}

// Type and access are not remembered with the disk, so they are asked as for a new sandbox.
export function RestoreDialog({ theme, disk, onClose }: { theme: Theme; disk: Disk; onClose(): void }) {
  const options = useOptions();
  const [chosen, setChosen] = useState("");
  const [grants, setGrants] = useState<string[]>([]);
  const { profiles, profile } = useProfile(options.data, chosen);
  return (
    <Dialog
      theme={theme}
      title={`Restore ${disk.name}?`}
      action="Restore"
      onSubmit={() => api.create({ name: disk.name, restore: true, ...(profile ? { profile: profile.name } : {}), ...(grants.length ? { grants } : {}) })}
      onClose={onClose}
    >
      <Note theme={theme} tone="normal">
        The sandbox comes back with its files, chats and sign-ins.
      </Note>
      {disk.repository ? <Note theme={theme}>{`Repository: ${repositoryText(disk.repository)}`}</Note> : null}
      {options.error ? (
        <Note theme={theme} tone="danger">
          {message(options.error)}
        </Note>
      ) : null}
      {profiles.length > 1 && profile ? (
        <SettingsCard>
          <Type profiles={profiles} value={profile.name} onChange={setChosen} />
        </SettingsCard>
      ) : null}
      {options.data ? <Grants options={options.data} chosen={grants} onChange={setGrants} /> : null}
    </Dialog>
  );
}

export function AccessDialog({ theme, workspace, options, onClose }: { theme: Theme; workspace: Workspace; options: Options; onClose(): void }) {
  const [grants, setGrants] = useState(workspace.grants);
  return (
    <Dialog theme={theme} title={`Access of ${workspace.name}`} action="Save" onSubmit={() => api.patch(workspace.name, { grants })} onClose={onClose}>
      <Note theme={theme}>Extra services this sandbox may use.</Note>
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
        The sandbox is removed and its agents end.
      </Note>
      <Note theme={theme} tone="normal">
        {`Its files are kept, and you can restore it under "Kept disks". Until you delete them there, no new sandbox can be named "${workspace.name}".`}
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

export function SignInDialog({
  theme,
  workspace,
  account,
  without,
  onClose,
}: {
  theme: Theme;
  workspace: Workspace;
  account: Account;
  // Set when this is asked in place of opening, as the repository isn't there.
  without?: (() => Promise<unknown>) | undefined;
  onClose(): void;
}) {
  return (
    <Dialog
      theme={theme}
      title={`Sign in to ${account.label}`}
      action="Sign in"
      onSubmit={() => signIn(workspace, account)}
      other={without ? { label: "Open without it", onSubmit: without } : undefined}
      onClose={onClose}
    >
      {without ? (
        <Note theme={theme} tone="normal">
          The repository isn't here yet. Signing in copies it into the sandbox.
        </Note>
      ) : null}
      <Note theme={theme} tone="normal">
        {signInWarning(account, workspace.name)}
      </Note>
    </Dialog>
  );
}
