import { Modal, ScrollView, SettingsCard, SettingsSelect, SettingsSwitch, TextInput } from "@getpaseo/plugin/client/ui";
import { createContext, useContext, useState, type ReactNode } from "react";
import { Text, View, type TextInputProps } from "react-native";
import type { Disk, Options, Workspace } from "./api";
import { Button, inputStyle, message, Note, useAction, type Theme } from "./controls";
import { api, useOptions, useRefresh } from "./data";
import { addDeleting, derivedName, emptyForm, forgetNewProject, formName, newWorkspace, repositoryText, sizeText, sizeValue, toggle, unlisted, type CreateForm } from "./model";
import { hideSandbox, store } from "./open";

// What Enter in one of a dialog's fields does.
const Enter = createContext<() => void>(() => {});

// A dialog that does one thing and closes when the server accepted it.
export function Dialog({
  theme,
  title,
  action,
  kind = "primary",
  ready = true,
  onSubmit,
  onClose,
  other,
  long = false,
  onCancel,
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
  // For a form that may not fit: it scrolls, and the buttons stay in view. It also closes as soon
  // as the server took the request.
  long?: boolean;
  // The Cancel button, as opposed to every other way of closing.
  onCancel?(): void;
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
        if (long) void refresh();
        else await refresh();
      }
      onClose();
    });
  const failure = error ? (
    <Note theme={theme} tone="danger" testID="kaw-dialog-error">
      {error}
    </Note>
  ) : null;
  const cancel = () => {
    onCancel?.();
    onClose();
  };
  const buttons = (
    <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
      <Button theme={theme} wide testID="kaw-cancel" label="Cancel" onPress={cancel} />
      {other ? <Button theme={theme} wide testID="kaw-other" label={other.label} disabled={busy} onPress={submit(other.onSubmit)} /> : null}
      <Button theme={theme} wide testID="kaw-confirm" kind={kind} label={busy ? "Please wait…" : action} disabled={busy || !ready} onPress={submit(onSubmit)} />
    </View>
  );
  const enter = () => {
    if (!busy && ready) submit(onSubmit)();
  };
  return (
    <Modal title={title} open onOpenChange={(open) => !open && onClose()}>
      <Enter.Provider value={enter}>
        {long ? (
          <Modal.Content scrollable={false} contentContainerStyle={{ flex: 1, padding: 0, gap: 0 }}>
            <ScrollView style={{ flex: 1 }} contentContainerStyle={{ padding: 24, gap: 16 }}>
              {children}
            </ScrollView>
            <View style={{ paddingHorizontal: 24, paddingVertical: 12, gap: 8, borderTopWidth: 1, borderTopColor: theme.colors.border }}>
              {failure}
              {buttons}
            </View>
          </Modal.Content>
        ) : (
          <Modal.Content>
            {children}
            {failure}
            {buttons}
          </Modal.Content>
        )}
      </Enter.Provider>
    </Modal>
  );
}

// As Paseo's own dialogs have a field: its label above, the whole line wide.
export function Field({ theme, testID, label, hint, ...input }: { theme: Theme; testID: string; label: string; hint?: string } & TextInputProps) {
  const enter = useContext(Enter);
  return (
    <View testID={testID} style={{ gap: 8 }}>
      <Text style={{ color: theme.colors.foregroundMuted, fontSize: theme.fontSize?.base ?? 14 }}>{label}</Text>
      <TextInput
        accessibilityLabel={label}
        autoCapitalize="none"
        autoCorrect={false}
        placeholderTextColor={theme.colors.foregroundMuted}
        onSubmitEditing={enter}
        style={inputStyle(theme)}
        {...input}
      />
      {hint ? <Text style={{ color: theme.colors.foregroundMuted, fontSize: theme.fontSize?.sm ?? 13 }}>{hint}</Text> : null}
    </View>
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

// What was typed for a new project is still there after the dialog was closed by a click beside
// it. Creating it or Cancel forgets it.
let typed = emptyForm;

export function CreateDialog({
  theme,
  disks,
  onCreated,
  onRestore,
  onClose,
}: {
  theme: Theme;
  disks: Disk[];
  onCreated(workspace: Workspace): void;
  onRestore(disk: Disk): void;
  onClose(): void;
}) {
  const options = useOptions();
  const [form, setForm] = useState<CreateForm>(typed);
  const [more, setMore] = useState(false);
  const set = (change: Partial<CreateForm>) => setForm((f) => (typed = { ...f, ...change }));
  const forget = () => void (typed = emptyForm);
  const { profiles, profile } = useProfile(options.data, form.profile);
  const longest = options.data?.maxNameLength;
  const name = formName(form, longest);
  const derived = derivedName(form.url, longest);
  const kept = disks.find((disk) => disk.name === name);
  return (
    <Dialog
      theme={theme}
      title="New project"
      action="Create"
      long
      ready={name !== "" && !kept}
      onSubmit={async () => {
        const workspace = await api.create(newWorkspace({ ...form, profile: profile?.name ?? "" }, longest));
        hideSandbox(workspace.serverID, false);
        forget();
        onCreated(workspace);
      }}
      onCancel={forget}
      onClose={onClose}
    >
      <Note theme={theme} testID="kaw-own-sandbox">
        The project runs in its own sandbox.
      </Note>
      <Field
        theme={theme}
        testID="kaw-url"
        label="Repository"
        hint="Its code is copied in. Leave empty to start without one."
        placeholder="https://github.com/you/project"
        defaultValue={form.url}
        autoFocus
        onChangeText={(url) => set({ url })}
      />
      <Field theme={theme} testID="kaw-ref" label="Branch (optional)" placeholder="main" defaultValue={form.ref} onChangeText={(ref) => set({ ref })} />
      <Field
        theme={theme}
        testID="kaw-name"
        label="Name"
        hint={derived ? "Leave empty to use the name shown" : "Lower-case letters, numbers and dashes"}
        placeholder={derived || "my-project"}
        defaultValue={form.name}
        onChangeText={(name) => set({ name })}
      />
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
        <>
          {profiles.length > 1 && profile ? (
            <SettingsCard>
              <Type profiles={profiles} value={profile.name} onChange={(name) => set({ profile: name })} />
            </SettingsCard>
          ) : null}
          <Field
            theme={theme}
            testID="kaw-storage"
            label="Disk space in GB"
            placeholder={profile ? sizeText(profile.storage) : ""}
            defaultValue={form.storage}
            keyboardType="numeric"
            onChangeText={(storage) => set({ storage })}
          />
        </>
      ) : null}
    </Dialog>
  );
}

// Type and access are not remembered with the disk, so they are asked as for a new sandbox.
export function RestoreDialog({ theme, disk, onCreated, onClose }: { theme: Theme; disk: Disk; onCreated(workspace: Workspace): void; onClose(): void }) {
  const options = useOptions();
  const [chosen, setChosen] = useState("");
  const [grants, setGrants] = useState<string[]>([]);
  const { profiles, profile } = useProfile(options.data, chosen);
  return (
    <Dialog
      theme={theme}
      title={`Restore ${disk.name}?`}
      action="Restore"
      onSubmit={async () => {
        const workspace = await api.create({ name: disk.name, restore: true, ...(profile ? { profile: profile.name } : {}), ...(grants.length ? { grants } : {}) });
        hideSandbox(workspace.serverID, false);
        onCreated(workspace);
      }}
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
      <Field theme={theme} testID="kaw-new-storage" label="New size in GB" keyboardType="numeric" autoFocus onChangeText={setStorage} />
    </Dialog>
  );
}

export function StopDialog({ theme, workspace, onClose }: { theme: Theme; workspace: Workspace; onClose(): void }) {
  return (
    <Dialog
      theme={theme}
      title={`Stop ${workspace.name}?`}
      action="Stop"
      onSubmit={async () => {
        await api.patch(workspace.name, { powerState: "Off" });
        forgetNewProject(store(), workspace.name);
      }}
      onClose={onClose}
    >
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
    addDeleting(store(), workspace);
    hideSandbox(workspace.serverID, true);
    forgetNewProject(store(), workspace.name);
    // Its disk is listed a moment after the workspace is gone.
    setTimeout(() => void refresh(), 3000);
  };
  return (
    <Dialog theme={theme} title={`Delete ${workspace.name}?`} action="Delete" kind="danger" onSubmit={remove} onClose={onClose}>
      <Note theme={theme} tone="normal">
        The project and its sandbox are removed, and its agents end.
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
      <Field theme={theme} testID="kaw-confirm-name" label={`Type ${disk.name} to confirm`} autoFocus onChangeText={setTyped} />
    </Dialog>
  );
}
