import { Modal, ScrollView, SettingsCard, SettingsSelect, SettingsSwitch, TextInput } from "@getpaseo/plugin/client/ui";
import { useQuery } from "@tanstack/react-query";
import { createContext, useContext, useState, type ReactNode } from "react";
import { Text, View, type TextInputProps } from "react-native";
import { projectsForget, projectsState } from "../shared/projects";
import { useAccounts } from "./account/data";
import type { Disk, GitAccount, Options, Workspace } from "./api";
import { Button, inputStyle, message, Note, useAction, type Theme } from "./controls";
import { api, useOptions, useRefresh, useServer } from "./data";
import { accountHost, accountsOn, addDeleting, defaultOptions, deletionText, heldAccount, keptFor, keptNameText, newWorkspace, repositoryText, sandboxName, sizeText, sizeValue, toggle, typedServer, unlisted, withAccount, type SandboxOptions } from "./model";
import { hideSandbox, store } from "./open";
import { useSetup } from "./setup/data";
import { switchHint, switchLabel } from "./setup/model";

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
  cancelLabel = "Cancel",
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
  cancelLabel?: string;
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
      <Button wide testID="kaw-cancel" label={cancelLabel} onPress={cancel} />
      {other ? <Button wide testID="kaw-other" label={other.label} disabled={busy} onPress={submit(other.onSubmit)} /> : null}
      <Button wide testID="kaw-confirm" kind={kind} label={busy ? "Please wait…" : action} disabled={busy || !ready} onPress={submit(onSubmit)} />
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

function Grants({ theme, options, chosen, onChange }: { theme: Theme; options: Options; chosen: string[]; onChange(grants: string[]): void }) {
  // Listed only while on: it can be switched off, not on again.
  const gone = unlisted(options.grants, chosen);
  if (!options.grants.length && !gone.length) return null;
  return (
    <View style={{ gap: 8 }}>
      <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.base ?? 14, fontWeight: "600" }}>Extra services</Text>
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
    </View>
  );
}

// The user's Git accounts, none without accounts here.
function useGitAccounts(): GitAccount[] {
  return useAccounts().data?.git?.accounts ?? [];
}

// Which account a sandbox uses on each server the user has one on: "None" or one of them.
function GitAccountChoices({ accounts, chosen, onChange }: { accounts: GitAccount[]; chosen: string[]; onChange(accounts: string[]): void }) {
  const hosts = [...new Set(accounts.map(accountHost))].sort();
  if (!hosts.length) return null;
  return (
    <SettingsCard>
      {hosts.map((host) => (
        <SettingsSelect
          key={host}
          testID={`kaw-git-account-on-${host}`}
          label={host}
          value={heldAccount(accounts, { gitAccounts: chosen }, host)?.id ?? ""}
          options={[{ label: "None", value: "" }, ...accountsOn(accounts, host).map((a) => ({ label: a.login, value: a.id }))]}
          onValueChange={(id) => {
            const account = accounts.find((a) => a.id === id);
            const others = accountsOn(accounts, host).map((a) => a.id);
            onChange(account ? withAccount(accounts, chosen, account) : chosen.filter((c) => !others.includes(c)));
          }}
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

// "Use my setup" of a sandbox to be made. Not shown with a gateway from before it.
function UseSetup({ value, onChange }: { value: boolean; onChange(on: boolean): void }) {
  if (!useSetup().data) return null;
  return (
    <SettingsCard>
      <SettingsSwitch testID="kaw-use-setup" label={switchLabel} hint={switchHint} value={value} onValueChange={onChange} />
    </SettingsCard>
  );
}

// What a new sandbox is made with: access, type, setup and disk.
export function SandboxFields({
  theme,
  options,
  value,
  onChange,
}: {
  theme: Theme;
  options: Options;
  value: SandboxOptions;
  onChange(value: SandboxOptions): void;
}) {
  const { profiles, profile } = useProfile(options, value.profile);
  const set = (change: Partial<SandboxOptions>) => onChange({ ...value, ...change });
  return (
    <>
      <Grants theme={theme} options={options} chosen={value.grants} onChange={(grants) => set({ grants })} />
      {profiles.length > 1 && profile ? (
        <SettingsCard>
          <Type profiles={profiles} value={profile.name} onChange={(name) => set({ profile: name })} />
        </SettingsCard>
      ) : null}
      <UseSetup value={value.useSetup !== false} onChange={(useSetup) => set({ useSetup })} />
      <Field
        theme={theme}
        testID="kaw-storage"
        label="Disk space in GB"
        placeholder={profile ? sizeText(profile.storage) : ""}
        defaultValue={value.storage}
        keyboardType="numeric"
        onChangeText={(storage) => set({ storage })}
      />
    </>
  );
}

// What was typed is still there after the dialog was closed by a click beside it. Creating the
// sandbox or Cancel forgets it.
let typed: { name?: string; options: SandboxOptions } = { options: defaultOptions };

export function NewSandboxDialog({ theme, workspaces, disks, onClose, onCreated }: { theme: Theme; workspaces: Workspace[]; disks: Disk[]; onClose(): void; onCreated?(name: string): void }) {
  const options = useOptions();
  const [form, setForm] = useState(typed);
  const set = (change: Partial<typeof typed>) => setForm((f) => (typed = { ...f, ...change }));
  const gitAccounts = useGitAccounts();
  const [chosen, setChosen] = useState<string[]>([]);
  const forget = () => void (typed = { options: defaultOptions });
  const withSetup = Boolean(useSetup().data);
  const [offered] = useState(() => sandboxName("", [...workspaces, ...disks]));
  const name = (form.name ?? offered).trim();
  const kept = disks.find((disk) => disk.name === name);
  const taken = workspaces.some((workspace) => workspace.name === name);
  return (
    <Dialog
      theme={theme}
      title="New sandbox"
      action="Create"
      // With accounts to choose or the setup's switch, a phone's sheet doesn't hold it all.
      long={gitAccounts.length > 0 || withSetup}
      ready={name !== "" && !kept && !taken}
      onSubmit={async () => {
        const workspace = await api.create(newWorkspace(name, form.options, [], chosen));
        hideSandbox(workspace.serverID, false);
        forget();
        onCreated?.(name);
      }}
      onCancel={forget}
      onClose={onClose}
    >
      <Field
        theme={theme}
        testID="kaw-name"
        label="Name"
        hint="Lower-case letters, numbers and dashes"
        defaultValue={form.name ?? offered}
        selectTextOnFocus
        autoFocus
        onChangeText={(name) => set({ name })}
      />
      {kept || taken ? (
        <Note theme={theme} tone="danger" testID="kaw-kept-name">
          {kept ? keptNameText(name) : `You already have a sandbox named ${name}.`}
        </Note>
      ) : null}
      {options.error ? (
        <Note theme={theme} tone="danger">
          {message(options.error)}
        </Note>
      ) : null}
      <GitAccountChoices accounts={gitAccounts} chosen={chosen} onChange={setChosen} />
      {options.data ? <SandboxFields theme={theme} options={options.data} value={form.options} onChange={(options) => set({ options })} /> : null}
    </Dialog>
  );
}

// Type and access are not remembered with the disk, so they are asked as for a new sandbox.
export function RestoreDialog({ theme, disk, onClose }: { theme: Theme; disk: Disk; onClose(): void }) {
  const options = useOptions();
  const [chosen, setChosen] = useState("");
  const [grants, setGrants] = useState<string[]>([]);
  const gitAccounts = useGitAccounts();
  const [accounts, setAccounts] = useState<string[]>([]);
  // As it last was on that disk, until switched here.
  const [setup, setSetup] = useState<boolean>();
  const { profiles, profile } = useProfile(options.data, chosen);
  return (
    <Dialog
      theme={theme}
      title={`Restore ${disk.name}?`}
      action="Restore"
      long={gitAccounts.length > 0 || disk.useSetup !== undefined}
      onSubmit={async () => {
        const workspace = await api.create({
          name: disk.name,
          restore: true,
          ...(profile ? { profile: profile.name } : {}),
          ...(grants.length ? { grants } : {}),
          ...(accounts.length ? { gitAccounts: accounts } : {}),
          ...(setup === undefined || setup === disk.useSetup ? {} : { useSetup: setup }),
        });
        hideSandbox(workspace.serverID, false);
      }}
      onClose={onClose}
    >
      <Note theme={theme} tone="normal">
        The sandbox comes back with its files, projects, chats and sign-ins.
      </Note>
      {disk.repository ? <Note theme={theme}>{`Repository: ${repositoryText(disk.repository)}`}</Note> : null}
      {disk.deletesAt ? <Note theme={theme} testID="kaw-restore-until">{`${deletionText(disk.deletesAt)} unless restored before.`}</Note> : null}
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
      <GitAccountChoices accounts={gitAccounts} chosen={accounts} onChange={setAccounts} />
      {options.data ? <Grants theme={theme} options={options.data} chosen={grants} onChange={setGrants} /> : null}
      {disk.useSetup !== undefined ? <UseSetup value={setup ?? disk.useSetup} onChange={setSetup} /> : null}
    </Dialog>
  );
}

// The servers a sandbox may clone and fetch from, besides what its type reaches, with a field to
// open one.
function GitServers({
  theme,
  servers,
  address,
  onAddress,
  onChange,
}: {
  theme: Theme;
  servers: string[];
  // What is typed and not opened yet.
  address: string;
  onAddress(address: string): void;
  onChange(servers: string[]): void;
}) {
  const [field, setField] = useState(0);
  const [error, setError] = useState<string | null>(null);
  const open = () => {
    if (!address.trim()) return;
    const typed = typedServer(address);
    if ("error" in typed) return setError(typed.error);
    onChange(toggle(servers, typed.server, true));
    setError(null);
    onAddress("");
    // An empty field again.
    setField((n) => n + 1);
  };
  return (
    <View testID="kaw-git-servers" style={{ gap: 8 }}>
      <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.base ?? 14, fontWeight: "600" }}>Git servers</Text>
      {servers.length ? (
        <SettingsCard>
          {servers.map((server) => (
            <View
              key={server}
              testID={`kaw-git-server-${server}`}
              style={{ flexDirection: "row", alignItems: "center", justifyContent: "space-between", gap: 8, paddingHorizontal: 16, paddingVertical: 8 }}
            >
              <Text style={{ flexShrink: 1, color: theme.colors.foreground, fontSize: theme.fontSize?.base ?? 14 }}>{server}</Text>
              <Button
                kind="remove"
                testID={`kaw-git-close-${server}`}
                label="×"
                accessibilityLabel={`Close ${server}`}
                onPress={() => onChange(toggle(servers, server, false))}
              />
            </View>
          ))}
        </SettingsCard>
      ) : null}
      <Text style={{ color: theme.colors.foregroundMuted, fontSize: theme.fontSize?.base ?? 14 }}>Address</Text>
      {/* Stretched, the field is as high as the button, whose height differs between computer and phone. */}
      <View style={{ flexDirection: "row", alignItems: "stretch", gap: 8 }}>
        <View testID="kaw-git-address" style={{ flex: 1 }}>
          <TextInput
            key={field}
            accessibilityLabel="Address"
            autoCapitalize="none"
            autoCorrect={false}
            placeholder="https://codeberg.org"
            placeholderTextColor={theme.colors.foregroundMuted}
            keyboardType="url"
            onChangeText={onAddress}
            onSubmitEditing={open}
            style={[inputStyle(theme), { flex: 1, minHeight: 0 }]}
          />
        </View>
        <Button testID="kaw-git-open" label="Open" disabled={!address.trim()} onPress={open} />
      </View>
      {error ? (
        <Note theme={theme} tone="danger" testID="kaw-git-error">
          {error}
        </Note>
      ) : null}
      <Note theme={theme}>Agents in this sandbox can read public repositories there. Open only servers you trust: an agent can also send data to them.</Note>
    </View>
  );
}

export function AccessDialog({ theme, workspace, options, onClose }: { theme: Theme; workspace: Workspace; options: Options; onClose(): void }) {
  const [grants, setGrants] = useState(workspace.grants);
  const [servers, setServers] = useState(workspace.gitServers ?? []);
  const [address, setAddress] = useState("");
  const gitAccounts = useGitAccounts();
  // Null until changed: then the list is left as it is.
  const [accounts, setAccounts] = useState<string[] | null>(null);
  const chosen = accounts ?? workspace.gitAccounts ?? [];
  const offersGrants = options.grants.length > 0 || workspace.grants.length > 0;
  const save = async () => {
    // What was typed counts, also without "Open".
    const typed = address.trim() ? typedServer(address) : null;
    if (typed && "error" in typed) throw new Error(typed.error);
    const gitServers = typed ? toggle(servers, typed.server, true) : servers;
    const same = (a: string[], b: string[]) => a.join(" ") === b.join(" ");
    // Only what changed, so that closing a server doesn't need the access to be offered still.
    const change = {
      ...(same(grants, workspace.grants) ? {} : { grants }),
      ...(same(gitServers, workspace.gitServers ?? []) ? {} : { gitServers }),
      ...(accounts === null || same(accounts, workspace.gitAccounts ?? []) ? {} : { gitAccounts: accounts }),
    };
    if (Object.keys(change).length) await api.patch(workspace.name, change);
  };
  return (
    <Dialog theme={theme} title={`Access of ${workspace.name}`} action="Save" long onSubmit={save} onClose={onClose}>
      {gitAccounts.length ? (
        <View testID="kaw-access-accounts" style={{ gap: 8 }}>
          <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.base ?? 14, fontWeight: "600" }}>Git accounts</Text>
          <GitAccountChoices accounts={gitAccounts} chosen={chosen} onChange={setAccounts} />
          <Note theme={theme}>Agents in this sandbox can do on a server all the chosen account can do there.</Note>
        </View>
      ) : null}
      <GitServers theme={theme} servers={servers} address={address} onAddress={setAddress} onChange={setServers} />
      {offersGrants ? <Grants theme={theme} options={options} chosen={grants} onChange={setGrants} /> : null}
      <Note theme={theme}>All projects in this sandbox can use these. After saving, running agents may have to repeat a request.</Note>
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
    <Dialog theme={theme} title={`Stop ${workspace.name}?`} action="Stop" onSubmit={() => api.patch(workspace.name, { powerState: "Off" })} onClose={onClose}>
      <Note theme={theme} tone="normal">
        Agents that are running in it end. Your files stay, and you can start it again.
      </Note>
    </Dialog>
  );
}

// Deletes a sandbox, and what was being set up in it.
export function useDeleteSandbox() {
  const refresh = useRefresh();
  const state = useServer(projectsState);
  const forget = useServer(projectsForget);
  return async (workspace: Workspace) => {
    await api.remove(workspace.name);
    addDeleting(store(), workspace);
    hideSandbox(workspace.serverID, true);
    // Only clears our list; the sandbox is deleted either way.
    void state({}).then(({ pending }) => Promise.all(pending.filter((p) => p.serverID === workspace.serverID).map((p) => forget({ id: p.id }))), () => {});
    // Its disk is listed a moment after the workspace is gone.
    setTimeout(() => void refresh(), 3000);
  };
}

export function DeleteDialog({ theme, workspace, onClose }: { theme: Theme; workspace: Workspace; onClose(): void }) {
  const remove = useDeleteSandbox();
  const options = useOptions();
  const days = options.data?.keptDiskDays;
  const state = useServer(projectsState);
  // Asked anew, as they are what goes.
  const projects = useQuery({ queryKey: ["projects-going", workspace.serverID], queryFn: () => state({ fresh: true }), gcTime: 0, retry: false });
  const names = [
    ...new Set([
      ...(projects.data?.known[workspace.serverID] ?? []).map((p) => p.name),
      ...(projects.data?.pending ?? []).filter((p) => p.serverID === workspace.serverID).map((p) => p.name),
    ]),
  ];
  return (
    <Dialog
      theme={theme}
      title={`Delete ${workspace.name}?`}
      action="Delete"
      kind="danger"
      ready={!projects.isPending && !options.isPending}
      onSubmit={() => remove(workspace)}
      onClose={onClose}
    >
      {names.length ? (
        <Note theme={theme} tone="normal" testID="kaw-delete-projects">
          {`These projects go with it: ${names.join(", ")}.`}
        </Note>
      ) : null}
      <Note theme={theme} tone="normal" testID="kaw-delete-kept">
        {`Its files, chats and sign-ins are kept${keptFor(days)}, and you can restore it under "Deleted sandboxes".${
          // Without the options it isn't known how long.
          options.error ? "" : ` ${days ? "Then they are deleted for good. Until then" : "Until you delete them there"}, no new sandbox can be named "${workspace.name}".`
        }`}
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
