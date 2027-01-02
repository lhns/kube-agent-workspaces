// Ours: what can be done with a sandbox, in the words of Paseo's plugin (plugin/client/dialogs.tsx).
import { useState } from "react";

import { api } from "./api";
import type { Disk, GitAccount, Options, Workspace } from "./rules/client/api";
import {
  accountHost,
  accountsOn,
  addDeleting,
  defaultOptions,
  deletionText,
  heldAccount,
  keptFor,
  keptNameText,
  newWorkspace,
  repositoryText,
  sandboxName,
  sizeText,
  sizeValue,
  toggle,
  typedServer,
  unlisted,
  withAccount,
  type SandboxOptions,
} from "./rules/client/model";
import { UseSetup } from "./setupOn";
import { Ask, Check, Choice, Field, Said, Text, useLoad } from "./ui";
import { Button } from "../components/ui/button";

interface Closing {
  onClose(): void;
  // The page reads its lists again.
  onDone(): void;
}

function Grants({ options, chosen, onChange }: { options: Options; chosen: string[]; onChange(grants: string[]): void }) {
  // Listed only while on: it can be switched off, not on again.
  const gone = unlisted(options.grants, chosen);
  if (!options.grants.length && !gone.length) return null;
  return (
    <div className="space-y-2" data-testid="kaw-grants">
      <div className="font-medium text-sm">Extra services</div>
      {gone.map((name) => (
        <Check key={name} label={name} hint="No longer offered to you" checked onChange={() => onChange(toggle(chosen, name, false))} />
      ))}
      {options.grants.map((grant) => (
        <Check
          key={grant.name}
          label={grant.name}
          hint={`Can reach ${grant.hosts.join(", ")}`}
          checked={chosen.includes(grant.name)}
          onChange={(on) => onChange(toggle(chosen, grant.name, on))}
        />
      ))}
    </div>
  );
}

// The user's Git accounts, none without accounts here.
export function useGitAccounts(): GitAccount[] {
  return useLoad(api.accounts).data?.git?.accounts ?? [];
}

// Which account a sandbox uses on each server the user has one on: "None" or one of them.
function GitAccountChoices({ accounts, chosen, onChange }: { accounts: GitAccount[]; chosen: string[]; onChange(accounts: string[]): void }) {
  const hosts = [...new Set(accounts.map(accountHost))].sort();
  if (!hosts.length) return null;
  return (
    <div className="space-y-2" data-testid="kaw-git-choices">
      <div className="font-medium text-sm">Git accounts</div>
      {hosts.map((host) => (
        <Choice
          key={host}
          label={host}
          value={heldAccount(accounts, { gitAccounts: chosen }, host)?.id ?? "none"}
          options={[{ value: "none", label: "None" }, ...accountsOn(accounts, host).map((a) => ({ value: a.id, label: a.login }))]}
          onChange={(id) => {
            const account = accounts.find((a) => a.id === id);
            const others = accountsOn(accounts, host).map((a) => a.id);
            onChange(account ? withAccount(accounts, chosen, account) : chosen.filter((c) => !others.includes(c)));
          }}
        />
      ))}
      <Text>Agents in this sandbox can do on a server all the chosen account can do there.</Text>
    </div>
  );
}

const profileOf = (options: Options | undefined, chosen: string) => {
  const profiles = options?.profiles ?? [];
  return { profiles, profile: profiles.find((p) => p.name === (chosen || "default")) ?? profiles[0] };
};

function Type({ profiles, value, onChange }: { profiles: Options["profiles"]; value: string; onChange(name: string): void }) {
  return <Choice label="Type" value={value} options={profiles.map((p) => ({ value: p.name, label: p.name }))} onChange={onChange} />;
}

// Access, type, setup and disk of a sandbox to be made.
export function SandboxFields({ options, value, onChange }: { options: Options; value: SandboxOptions; onChange(value: SandboxOptions): void }) {
  const set = (change: Partial<SandboxOptions>) => onChange({ ...value, ...change });
  const { profiles, profile } = profileOf(options, value.profile);
  return (
    <>
      <Grants options={options} chosen={value.grants} onChange={(grants) => set({ grants })} />
      {profiles.length > 1 && profile ? <Type profiles={profiles} value={profile.name} onChange={(p) => set({ profile: p })} /> : null}
      <UseSetup value={value.useSetup !== false} onChange={(useSetup) => set({ useSetup })} />
      <Field
        label="Disk space in GB"
        inputMode="numeric"
        placeholder={profile ? sizeText(profile.storage) : ""}
        value={value.storage}
        onChange={(e) => set({ storage: e.target.value })}
      />
    </>
  );
}

export function NewSandboxDialog({ options, workspaces, disks, ...closing }: Closing & {
  options: Options | undefined;
  workspaces: Workspace[];
  disks: Disk[];
}) {
  const [offered] = useState(() => sandboxName("", [...workspaces, ...disks]));
  const [typed, setTyped] = useState<string | null>(null);
  const [form, setForm] = useState<SandboxOptions>(defaultOptions);
  const gitAccounts = useGitAccounts();
  const [accounts, setAccounts] = useState<string[]>([]);
  const name = (typed ?? offered).trim();
  const kept = disks.some((disk) => disk.name === name);
  const taken = workspaces.some((workspace) => workspace.name === name);
  return (
    <Ask
      title="New sandbox"
      action="Create"
      ready={name !== "" && !kept && !taken}
      onSubmit={() => api.create(newWorkspace(name, form, [], accounts))}
      {...closing}
    >
      <Field label="Name" hint="Lower-case letters, numbers and dashes" value={typed ?? offered} onChange={(e) => setTyped(e.target.value)} />
      {kept || taken ? (
        <Text tone="danger">{kept ? keptNameText(name) : `You already have a sandbox named ${name}.`}</Text>
      ) : null}
      <GitAccountChoices accounts={gitAccounts} chosen={accounts} onChange={setAccounts} />
      {options ? <SandboxFields options={options} value={form} onChange={setForm} /> : null}
    </Ask>
  );
}

// Type and access are not remembered with the disk, so they are asked as for a new sandbox.
export function RestoreDialog({ disk, options, ...closing }: Closing & { disk: Disk; options: Options | undefined }) {
  const [chosen, setChosen] = useState("");
  const [grants, setGrants] = useState<string[]>([]);
  const gitAccounts = useGitAccounts();
  const [accounts, setAccounts] = useState<string[]>([]);
  // As it last was on that disk, until switched here.
  const [setup, setSetup] = useState<boolean>();
  const { profiles, profile } = profileOf(options, chosen);
  return (
    <Ask
      title={`Restore ${disk.name}?`}
      action="Restore"
      onSubmit={() =>
        api.create({
          name: disk.name,
          restore: true,
          ...(profile ? { profile: profile.name } : {}),
          ...(grants.length ? { grants } : {}),
          ...(accounts.length ? { gitAccounts: accounts } : {}),
          ...(setup === undefined || setup === disk.useSetup ? {} : { useSetup: setup }),
        })
      }
      {...closing}
    >
      <Text tone="normal">The sandbox comes back with its files, projects, chats and sign-ins.</Text>
      {disk.repository ? <Text>{`Repository: ${repositoryText(disk.repository)}`}</Text> : null}
      {disk.deletesAt ? <Text>{`${deletionText(disk.deletesAt)} unless restored before.`}</Text> : null}
      {profiles.length > 1 && profile ? <Type profiles={profiles} value={profile.name} onChange={setChosen} /> : null}
      <GitAccountChoices accounts={gitAccounts} chosen={accounts} onChange={setAccounts} />
      {options ? <Grants options={options} chosen={grants} onChange={setGrants} /> : null}
      {disk.useSetup !== undefined ? <UseSetup value={setup ?? disk.useSetup} onChange={setSetup} /> : null}
    </Ask>
  );
}

// The servers a sandbox may clone and fetch from, besides what its type reaches.
function GitServers({ servers, address, onAddress, onChange }: {
  servers: string[];
  // What is typed and not opened yet.
  address: string;
  onAddress(address: string): void;
  onChange(servers: string[]): void;
}) {
  const [error, setError] = useState("");
  const open = () => {
    if (!address.trim()) return;
    const typed = typedServer(address);
    if ("error" in typed) return setError(typed.error);
    onChange(toggle(servers, typed.server, true));
    setError("");
    onAddress("");
  };
  return (
    <div className="space-y-2" data-testid="kaw-git-servers">
      <div className="font-medium text-sm">Git servers</div>
      {servers.map((server) => (
        <div key={server} className="flex items-center justify-between gap-2 rounded-md border px-3 py-1">
          <span className="wrap-anywhere min-w-0 text-sm">{server}</span>
          <Button type="button" size="icon-xs" variant="ghost" aria-label={`Close ${server}`} onClick={() => onChange(toggle(servers, server, false))}>
            ×
          </Button>
        </div>
      ))}
      <div className="flex items-end gap-2">
        <div className="min-w-0 flex-1">
          <Field
            label="Address"
            placeholder="https://codeberg.org"
            inputMode="url"
            value={address}
            onChange={(e) => onAddress(e.target.value)}
            onKeyDown={(e) => {
              // Enter opens the server; it doesn't save the dialog.
              if (e.key !== "Enter" || !address.trim()) return;
              e.preventDefault();
              open();
            }}
          />
        </div>
        <Button type="button" variant="outline" disabled={!address.trim()} onClick={open}>
          Open
        </Button>
      </div>
      {error ? <Text tone="danger">{error}</Text> : null}
      <Text>Agents in this sandbox can read public repositories there. Open only servers you trust: an agent can also send data to them.</Text>
    </div>
  );
}

export function AccessDialog({ workspace, options, ...closing }: Closing & { workspace: Workspace; options: Options }) {
  const [grants, setGrants] = useState(workspace.grants);
  const [servers, setServers] = useState(workspace.gitServers ?? []);
  const [address, setAddress] = useState("");
  const gitAccounts = useGitAccounts();
  // Null until changed: then the list is left as it is.
  const [accounts, setAccounts] = useState<string[] | null>(null);
  const save = async () => {
    // What was typed counts, also without "Open".
    const typed = address.trim() ? typedServer(address) : null;
    if (typed && "error" in typed) throw new Said(typed.error);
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
    <Ask title={`Access of ${workspace.name}`} action="Save" onSubmit={save} {...closing}>
      <GitAccountChoices accounts={gitAccounts} chosen={accounts ?? workspace.gitAccounts ?? []} onChange={setAccounts} />
      <GitServers servers={servers} address={address} onAddress={setAddress} onChange={setServers} />
      <Grants options={options} chosen={grants} onChange={setGrants} />
      <Text>All projects in this sandbox can use these. After saving, running agents may have to repeat a request.</Text>
    </Ask>
  );
}

export function DiskDialog({ workspace, ...closing }: Closing & { workspace: Workspace }) {
  const [storage, setStorage] = useState("");
  return (
    <Ask
      title={`Disk space of ${workspace.name}`}
      action="Enlarge"
      ready={storage.trim() !== ""}
      onSubmit={() => api.patch(workspace.name, { storage: sizeValue(storage) })}
      {...closing}
    >
      <Text tone="normal">{`It has ${sizeText(workspace.storage)} now. Disk space can be added, but not taken away again.`}</Text>
      <Field label="New size in GB" inputMode="numeric" autoFocus value={storage} onChange={(e) => setStorage(e.target.value)} />
    </Ask>
  );
}

export function StopDialog({ workspace, ...closing }: Closing & { workspace: Workspace }) {
  return (
    <Ask title={`Stop ${workspace.name}?`} action="Stop" onSubmit={() => api.patch(workspace.name, { powerState: "Off" })} {...closing}>
      <Text tone="normal">Agents that are running in it end. Your files stay, and you can start it again.</Text>
    </Ask>
  );
}

export async function deleteSandbox(workspace: Workspace) {
  await api.remove(workspace.name);
  addDeleting(localStorage, workspace);
}

// What a deletion keeps, and until when.
export function keptText(name: string, days: number | undefined, known: boolean) {
  const kept = `Its files, chats and sign-ins are kept${keptFor(days)}, and you can restore it under "Deleted sandboxes".`;
  // Without the options it isn't known how long.
  if (!known) return kept;
  return `${kept} ${days ? "Then they are deleted for good. Until then" : "Until you delete them there"}, no new sandbox can be named "${name}".`;
}

export function DeleteDialog({ workspace, options, projects, ...closing }: Closing & {
  workspace: Workspace;
  options: Options | undefined;
  projects: string[] | undefined;
}) {
  return (
    <Ask title={`Delete ${workspace.name}?`} action="Delete" danger onSubmit={() => deleteSandbox(workspace)} {...closing}>
      {projects?.length ? <Text tone="normal" data-testid="kaw-delete-projects">{`These projects go with it: ${projects.join(", ")}.`}</Text> : null}
      <Text tone="normal" data-testid="kaw-delete-kept">{keptText(workspace.name, options?.keptDiskDays, options !== undefined)}</Text>
    </Ask>
  );
}

export function DeleteKeptDialog({ disk, onDeleted, ...closing }: Closing & { disk: Disk; onDeleted(): void }) {
  const [typed, setTyped] = useState("");
  return (
    <Ask
      title={`Delete the disk of ${disk.name}?`}
      action="Delete"
      danger
      ready={typed.trim() === disk.name}
      onSubmit={async () => {
        await api.deleteDisk(disk.name);
        onDeleted();
      }}
      {...closing}
    >
      <Text tone="normal">Its files are gone for good. Nobody can bring them back.</Text>
      <Text tone="normal">{`The name "${disk.name}" is free again afterwards.`}</Text>
      <Field label={`Type ${disk.name} to confirm`} autoFocus value={typed} onChange={(e) => setTyped(e.target.value)} />
    </Ask>
  );
}
