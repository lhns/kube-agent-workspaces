// What the screen shows, without React, so that it can be tested.
import { freeName, repositoryName, slug } from "../shared/project-rules.ts";
import type { Cost, Disk, GitAccount, GitCheck, NewWorkspace, Options, Phase, Workspace } from "./api";

export const stateLabel: Record<Phase, string> = {
  Off: "Stopped",
  Starting: "Starting…",
  Running: "Running",
  Stopping: "Stopping…",
  Error: "Problem",
};

// What a sandbox is doing, in words.
export function stateText({ phase, waitsForRoom }: Pick<Workspace, "phase" | "waitsForRoom">): string {
  return waitsForRoom ? "Waiting for room" : stateLabel[phase];
}

export interface MenuSandbox {
  id: string;
  label: string;
  state: string;
  tone: "running" | "busy" | "stopped" | "problem";
  // Why it waits or what is wrong, where there is something to say.
  note?: string;
}

const tones = { Off: "stopped", Starting: "busy", Running: "running", Stopping: "busy", Error: "problem" } as const;

// The sandboxes as the menu at the bottom of the sidebar lists them.
export function menuSandboxes(workspaces: Workspace[], store: Store | undefined): MenuSandbox[] {
  return workspaces
    .filter((w) => !isDeleting(store, w))
    .sort((a, b) => a.name.localeCompare(b.name))
    .map((w) => {
      const phase = awaited(w);
      const note = w.waitsForRoom || phase === "Error" ? shownMessage(w.message ?? "") : "";
      return { id: w.serverID, label: w.name, state: stateText({ ...w, phase }), tone: tones[phase], ...(note ? { note } : {}) };
    });
}

// The phase, counting what was asked for and isn't seen yet: a sandbox just started isn't stopped.
function awaited({ powerState, phase }: Pick<Workspace, "powerState" | "phase">): Phase {
  if (powerState === "On" && phase === "Off") return "Starting";
  if (powerState === "Off" && phase === "Running") return "Stopping";
  return phase;
}

// Often while something is on its way, else now and then.
export function pollInterval(workspaces: Workspace[] | undefined, deleting = false): number {
  const changing = deleting || workspaces?.some(
    (w) =>
      w.phase === "Starting" ||
      w.phase === "Stopping" ||
      // Asked for, not yet seen.
      (w.powerState === "On" && w.phase === "Off") ||
      (w.powerState === "Off" && w.phase === "Running"),
  );
  return changing ? 5000 : 30000;
}

export function dollars(amount: string): string {
  const value = Number(amount);
  if (!Number.isFinite(value)) return `$${amount}`;
  // Fractions of a cent are not nothing.
  return value > 0 && value < 0.005 ? "less than $0.01" : `$${value.toFixed(2)}`;
}

export function costText(cost: Cost): string {
  return `${dollars(cost.spend)} of ${dollars(cost.budget)}`;
}

const units: Record<string, string> = { Mi: "MB", Gi: "GB", Ti: "TB", M: "MB", G: "GB", T: "TB" };

export function sizeText(storage: string): string {
  const match = /^([0-9]+(?:\.[0-9]+)?)([A-Za-z]+)$/.exec(storage);
  const unit = match && units[match[2]!];
  return unit ? `${match[1]} ${unit}` : storage;
}

// A bare number is in GB. Anything else goes to the server as written, which judges it.
export function sizeValue(input: string): string {
  const text = input.trim().replace(/\s*GB$/i, "").replace(",", ".");
  return /^[0-9]+(\.[0-9]+)?$/.test(text) ? `${text}Gi` : input.trim();
}

// The day, as the user writes it and where they are. With the year only if it is far off.
export function deletionText(deletesAt: string, now = Date.now()): string {
  const at = new Date(deletesAt);
  const year = at.getTime() - now > 300 * 86400000 ? "numeric" : undefined;
  return `Deleted for good on ${at.toLocaleDateString(undefined, { day: "numeric", month: "long", year })}`;
}

export function deletionSoon(deletesAt: string, now = Date.now()): boolean {
  return Date.parse(deletesAt) - now <= 3 * 86400000;
}

// " for 14 days", or nothing where disks are kept for ever.
export function keptFor(days: number | undefined): string {
  return days ? ` for ${days} ${days === 1 ? "day" : "days"}` : "";
}

// The same name can be kept again later, as another disk.
export function diskKey(disk: Disk): string {
  return `${disk.name} ${disk.createdAt}`;
}

export function repositoryText({ url, ref }: { url: string; ref?: string }): string {
  return url.replace(/^https:\/\/|\.git$/g, "") + (ref ? ` (${ref})` : "");
}

// What a new sandbox is made with, besides its name.
export interface SandboxOptions {
  profile: string;
  storage: string;
  grants: string[];
  // Left out is on.
  useSetup?: boolean;
}

export const defaultOptions: SandboxOptions = { profile: "", storage: "", grants: [] };

// The sandboxes whose projects our Paseo takes out of the sidebar (patches/paseo/0012): those
// being deleted, until the server they are reached through no longer lists them. The time ends the
// hiding of one that wasn't deleted after all.
const HIDDEN = "kaw-hidden-hosts";

export function hideHost(store: Store | undefined, serverID: string, hide: boolean, now: number): void {
  if (!store) return;
  // A broken value counts as none: this runs after the server took a request.
  let kept: [string, number][] = [];
  try {
    kept = Object.entries(JSON.parse(store.getItem(HIDDEN) ?? "{}") as Record<string, number>);
  } catch {}
  const others = kept.filter(([id, until]) => id !== serverID && until > now);
  store.setItem(HIDDEN, JSON.stringify(Object.fromEntries(hide ? [...others, [serverID, now + 5 * 60_000]] : others)));
}

// The sandbox's message as it is shown, as a sentence. That the repository wasn't cloned
// (internal/render), the card says in its own words.
export function shownMessage(message: string): string {
  const said = message.replace(/(?: Also: )?the repository was not cloned at the last start.*$/, "").trim();
  if (!said) return "";
  return said[0]!.toUpperCase() + said.slice(1) + (/[.!?…]$/.test(said) ? "" : ".");
}

// The same under "Starting the sandbox …", where only waiting for it adds nothing.
export function startingMessage(message: string): string {
  const said = shownMessage(message);
  return /^Waiting for the sandbox( to answer)?\.$/.test(said) ? "" : said;
}

// The name a new sandbox gets from the project it is made for: one the server accepts
// (internal/names) that no sandbox or kept disk has.
export function sandboxName(project: string, taken: readonly { name: string }[], longest = 25): string {
  // Room for the number.
  let name = slug(project, longest - 3).replace(/(-proxy|-)+$/, "");
  if (!name || name.startsWith("home-")) name = "sandbox";
  return freeName(name, (n) => taken.some((t) => t.name === n));
}

export type Store = { getItem(key: string): string | null; setItem(key: string, value: string): void };

// Which of the plugin's screens the address shows.
export type Place = { screenId: "workspaces" } | { screenId: "project"; id: string } | null;

export function placeOf(pathname: string, search: string): Place {
  // Paseo's address of a plugin's screen; it puts `param.` before a screen's params.
  const screen = /\/plugin\/kube-agent-workspaces\/surface\/([a-z-]+)/.exec(pathname)?.[1];
  if (screen === "workspaces") return { screenId: "workspaces" };
  return screen === "project" ? { screenId: "project", id: new URLSearchParams(search).get("param.id") ?? "" } : null;
}

// Sandboxes this browser asked to delete. The server lists them as before until they are gone.
const DELETING = "kaw-deleting";

function deletingList(store: Store | undefined): string[] {
  try {
    const list: unknown = JSON.parse(store?.getItem(DELETING) ?? "[]");
    return Array.isArray(list) ? list.filter((key) => typeof key === "string") : [];
  } catch {
    return [];
  }
}

function saveDeleting(store: Store | undefined, list: string[]): void {
  try {
    store?.setItem(DELETING, JSON.stringify(list));
  } catch {
    // Only the "Deleting…" is lost.
  }
}

// A later sandbox of the same name is another one.
const sandboxKey = ({ name, createdAt }: Pick<Workspace, "name" | "createdAt">) => `${name} ${createdAt}`;

export function addDeleting(store: Store | undefined, workspace: Workspace): void {
  saveDeleting(store, [...deletingList(store), sandboxKey(workspace)]);
}

export function isDeleting(store: Store | undefined, workspace: Workspace): boolean {
  return deletingList(store).includes(sandboxKey(workspace));
}

export function pruneDeleting(store: Store | undefined, workspaces: Workspace[]): void {
  const list = deletingList(store);
  if (list.length) saveDeleting(store, list.filter((key) => workspaces.some((w) => sandboxKey(w) === key)));
}

// The server of a repository's address, as sandboxes name it, or null.
export function serverOf(url: string): string | null {
  try {
    const { protocol, host } = new URL(url.trim());
    return protocol === "https:" && host ? host : null;
  } catch {
    return null;
  }
}

// The forms that name a repository over SSH or git's own protocol, as the https address that
// sandboxes use; null for anything else, which is then taken as typed. An SSH port says nothing
// about https, and a local path, an IP address or a name starting with "-" stays what it is.
export function httpsAddress(typed: string): string | null {
  const text = typed.trim();
  const url = /^(?:ssh:\/\/(?:([^@/\s]+)@)?([^/:\s]+)(?::\d+)?|git:\/\/()([^/:\s]+)(?::\d+)?)\/(\S+)$/i.exec(text);
  // As git reads "user@host:path"; without a user it couldn't be told from a port.
  const scp = url ? null : /^([^@/:\s]+)@([^/:\s]+):(\S+)$/.exec(text);
  const [user, host, path] = url ? [url[1], url[2] ?? url[4], url[5]] : scp ? [scp[1], scp[2], scp[3]] : [];
  if (!host || !path || (user && !/^[A-Za-z0-9._][A-Za-z0-9._-]*$/.test(user))) return null;
  const labels = host.toLowerCase().split(".");
  if (labels.length < 2 || !labels.every((l) => /^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/.test(l)) || /^\d/.test(labels.at(-1)!)) return null;
  const folders = path.replace(/^\/+|\/+$/g, "");
  if (!folders || /[?#\\]/.test(folders) || folders.split("/").some((f) => /^[-~]|^\.\.?$/.test(f))) return null;
  return `https://${host.toLowerCase()}/${folders}`;
}

export const sshOnlyText = (host: string) => `${host} only seems to offer SSH. Sandboxes connect over https.`;

// What was typed to open a server: its name, or the address of something there.
export function typedServer(input: string): { server: string } | { error: string } {
  const text = (httpsAddress(input) ?? input).trim().toLowerCase();
  const server = serverOf(text.includes("://") ? text : `https://${text}`);
  return !server || text.includes("@") ? { error: "Use the address that starts with https://" } : { server };
}

// Whether a sandbox reaches a server's repositories. Every profile of ours has GitHub.
export function isOpen({ gitServers }: Pick<Workspace, "gitServers">, server: string): boolean {
  return server === "github.com" || (gitServers ?? []).includes(server);
}

export const privateText = (host: string) =>
  `${host} leads to a private address here, and sandboxes may not connect to those. If this is your own server, the administrator can allow it: accounts.gitServers in the chart.`;

// What the New project sheet says about a typed address; `refused`: it can't be created from.
export function lookText({ host, state, to }: GitCheck): { text: string; refused: boolean } | null {
  switch (state) {
    case "private":
      return { text: privateText(host), refused: true };
    case "moved":
      return { text: `This address leads to ${to}. Use that one.`, refused: true };
    case "unreachable":
      return { text: `${host} can't be reached.`, refused: false };
    case "login":
      return { text: `This repository is private or doesn't exist. Choose an account on ${host}.`, refused: false };
    default:
      return null;
  }
}

// Whose mark an account or its server gets; undefined: git's own icon.
export function forgeOf(account: Pick<GitAccount, "kind" | "server">): string | undefined {
  if (account.kind === "git") return undefined;
  return account.server === "https://codeberg.org" ? "codeberg" : account.kind;
}

// The server of a Git account, as sandboxes name servers.
export const accountHost = ({ server }: Pick<GitAccount, "server">) => server.replace(/^https:\/\//, "");

export const accountName = (account: Pick<GitAccount, "server" | "login">) => `${account.login} on ${accountHost(account)}`;

export const accountsOn = (accounts: readonly GitAccount[], host: string) => accounts.filter((a) => accountHost(a) === host);

// The account of this server that the sandbox has, if it has one.
export function heldAccount(accounts: readonly GitAccount[], { gitAccounts }: Pick<Workspace, "gitAccounts">, host: string): GitAccount | undefined {
  return accountsOn(accounts, host).find((a) => (gitAccounts ?? []).includes(a.id));
}

// A sandbox's accounts with this one in place of any other on its server.
export function withAccount(accounts: readonly GitAccount[], held: readonly string[], account: GitAccount): string[] {
  const same = accountsOn(accounts, accountHost(account)).map((a) => a.id);
  return [...held.filter((id) => !same.includes(id)), account.id].sort();
}

// Which account a repository gets until one is chosen by hand. A search result gets the one that
// found it, if it is private or may be pushed to. A pasted address that no account found gets the
// only account there is on its server: a new sandbox has none otherwise.
export function presetAccount(
  accounts: readonly GitAccount[],
  host: string,
  found: { account: string; visibility: string; canPush: boolean } | undefined,
): string | null {
  if (found) return found.canPush || found.visibility !== "public" ? found.account : null;
  const there = accountsOn(accounts, host);
  return there.length === 1 ? there[0]!.id : null;
}

// What Create changes for the sandbox, said under it, and what the button is then called.
export function sandboxChange(
  accounts: readonly GitAccount[],
  workspace: Pick<Workspace, "name" | "gitServers" | "gitAccounts"> & { powerState?: Workspace["powerState"] },
  host: string | null,
  chosen: GitAccount | undefined,
): { note: string; action: string; opens?: boolean } {
  const unchanged = { note: "", action: "Create project" };
  if (!host) return unchanged;
  const held = heldAccount(accounts, workspace, host);
  if (chosen) {
    if (held?.id === chosen.id) return unchanged;
    if (held) {
      return {
        note: `${workspace.name} uses ${held.login} on ${host}. A sandbox has one account per server, so all projects in ${workspace.name} switch to ${chosen.login}. To keep both, choose New sandbox.`,
        action: "Switch and create",
      };
    }
    return { note: `${workspace.name} can't use ${accountName(chosen)} yet. All projects in ${workspace.name} will be able to.`, action: "Allow and create" };
  }
  if (held || isOpen(workspace, host)) return unchanged;
  return { note: opensText(host, workspace.powerState === "Off"), action: "Create project", opens: true };
}

// What is said where Create opens a typed server for the sandbox.
export const opensText = (host: string, stopped = false) =>
  stopped ? `It will be started, and its agents can connect to ${host}.` : `Its agents will be able to connect to ${host}.`;

// What is said under a new project's fields of where it goes, and what the button is then called.
// `workspace`: the sandbox chosen, none for one of its own, called `newName` ("" while there is
// nothing to name it after). `host`: of the repository's server, where it can be created from.
export function destinationText(
  accounts: readonly GitAccount[],
  workspace: (Pick<Workspace, "name" | "gitServers" | "gitAccounts"> & { powerState?: Workspace["powerState"] }) | undefined,
  host: string | null,
  account: GitAccount | undefined,
  newName: string,
  costs: boolean,
): { note: string; action: string } {
  if (!workspace) {
    const uses = account ? `, which can use ${accountName(account)}` : "";
    const opens = host && !account && !isOpen({}, host) ? opensText(host) : "";
    const its = newName ? `It gets its own sandbox, called ${newName}${uses}.` : "";
    return { note: [its, opens].filter(Boolean).join(" "), action: "Create project" };
  }
  const change = sandboxChange(accounts, workspace, host, account);
  const stopped = workspace.powerState === "Off" ? "It is stopped and will be started." : "";
  // Where a server is opened that says it all.
  const rest = change.opens ? [change.note] : [change.note, stopped, sharedText(costs)];
  return { note: [`It goes into the sandbox ${workspace.name}.`, ...rest].filter(Boolean).join(" "), action: change.action };
}

// What the accounts are searched for: for a typed address, its repository.
export function searchQuery(typed: string): string {
  if (!serverOf(typed)) return typed.trim();
  return new URL(typed.trim()).pathname.replace(/^\/+|\/+$|\.git$/g, "");
}

// Two ways of writing one repository's address.
export const foundKey = (url: string) => url.trim().toLowerCase().replace(/\/+$/, "").replace(/\.git$/, "");

// Which sandboxes use an account.
export function usedByText(workspaces: readonly Pick<Workspace, "name" | "gitAccounts">[], id: string): string {
  const names = workspaces.filter((w) => w.gitAccounts?.includes(id)).map((w) => w.name);
  return names.length ? `Used by ${names.join(", ")}` : "Not used by any sandbox";
}

// Empty fields are left out, so that the server's defaults apply.
export function newWorkspace(name: string, { profile, storage, grants, useSetup }: SandboxOptions, gitServers: string[] = [], gitAccounts: string[] = []): NewWorkspace {
  return {
    name,
    ...(gitServers.length ? { gitServers } : {}),
    ...(gitAccounts.length ? { gitAccounts } : {}),
    ...(profile ? { profile } : {}),
    ...(storage.trim() ? { storage: sizeValue(storage) } : {}),
    ...(grants.length ? { grants } : {}),
    // Only when switched off: on is the server's default, and one from before knows neither.
    ...(useSetup === false ? { useSetup } : {}),
  };
}

// The line under a chosen sandbox: what its projects share.
export function sharedText(costs: boolean): string {
  return `Projects in one sandbox share its files, access, disk${costs ? ", Git accounts and cost limit" : " and Git accounts"}.`;
}

export function keptNameText(name: string): string {
  return `The disk of a deleted sandbox "${name}" is kept. Choose another name, or restore it on the Sandboxes page.`;
}

// The folder the sandbox's own repository is cloned into (internal/names).
export function repositoryPath({ repository }: Pick<Workspace, "repository">): string | null {
  return repository ? `/workspace/${repositoryName(repository.url)}` : null;
}

// Whether the last start left the sandbox without its repository. `cloned`: Paseo knows a git
// project in its folder by now.
export function missingRepository({ repositoryMissing, phase }: Workspace, cloned: boolean): boolean {
  return Boolean(repositoryMissing) && phase === "Running" && !cloned;
}

export function toggle(list: string[], name: string, on: boolean): string[] {
  const rest = list.filter((n) => n !== name);
  return on ? [...rest, name].sort() : rest;
}

// What a sandbox holds that the user can't be offered (any more).
export function unlisted(offered: Options["grants"], held: string[]): string[] {
  return held.filter((name) => !offered.some((grant) => grant.name === name));
}

// One action at a time: a second press before the screen has caught up does nothing.
// Our server half's technical errors, such as a refused input, are not for the user: the detail
// goes to the console. What it refuses on purpose it answers in words.
export const SERVER_FAILED = "Something went wrong here. Try again.";
export function plain<Input, Output>(call: (input: Input) => Promise<Output>): (input: Input) => Promise<Output> {
  return async (input) => {
    try {
      return await call(input);
    } catch (error) {
      console.error("kaw: a call to the server half failed", error);
      throw new Error(SERVER_FAILED);
    }
  };
}

export function guard() {
  let busy = false;
  return async (action: () => Promise<void>): Promise<void> => {
    if (busy) return;
    busy = true;
    try {
      await action();
    } finally {
      busy = false;
    }
  };
}
