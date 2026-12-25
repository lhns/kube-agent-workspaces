// What the screen shows, without React, so that it can be tested.
import type { Cost, Disk, NewWorkspace, Options, Phase, Workspace } from "./api";

export const stateLabel: Record<Phase, string> = {
  Off: "Stopped",
  Starting: "Starting…",
  Running: "Running",
  Stopping: "Stopping…",
  Error: "Problem",
};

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

// The same name can be kept again later, as another disk.
export function diskKey(disk: Disk): string {
  return `${disk.name} ${disk.createdAt}`;
}

export function repositoryText({ url, ref }: { url: string; ref?: string }): string {
  return url.replace(/^https:\/\/|\.git$/g, "") + (ref ? ` (${ref})` : "");
}

export interface CreateForm {
  name: string;
  url: string;
  ref: string;
  profile: string;
  storage: string;
  grants: string[];
}

export const emptyForm: CreateForm = { name: "", url: "", ref: "", profile: "", storage: "", grants: [] };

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

// The sandbox's message as its card shows it: that the repository wasn't cloned (internal/render),
// the card says in its own words.
export function cardMessage(message: string): string {
  return message.replace(/(?: Also: )?the repository was not cloned at the last start.*$/, "");
}

// Whether the GitHub sign-in can copy in a repository that wasn't cloned.
export function onGitHub(url: string): boolean {
  return /^https:\/\/github\.com\//i.test(url);
}

// The folder the repository is cloned into (internal/names).
function repositoryDir(url: string): string {
  const path = url.replace(/\/+$/, "");
  return path.slice(path.lastIndexOf("/") + 1).replace(/\.git$/, "");
}

// The name a new sandbox gets from its repository: what the server accepts (internal/names), or
// "" when the URL gives nothing to go by and a name has to be typed.
export function derivedName(url: string, longest = 25): string {
  const full = url.trim();
  if (!/^https:\/\/[^/]+\/+[^/]/i.test(full)) return "";
  const name = repositoryDir(full)
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^[^a-z]+/, "")
    .slice(0, longest)
    .replace(/(-proxy|-)+$/, "");
  return name.startsWith("home-") ? "" : name;
}

export function formName(form: CreateForm, longest?: number): string {
  return form.name.trim() || derivedName(form.url, longest);
}

// Whether something that asked for the new-sandbox dialog did so just now: the request stays in
// the page's address, and a reload is not a new one.
export function isRecent(asked: string | undefined, now: number): boolean {
  return now - Number(asked) < 10000;
}

export type Store = { getItem(key: string): string | null; setItem(key: string, value: string): void };

const NEW_PROJECTS = "kaw-new-projects";

// A sandbox created in this browser whose project wasn't opened yet. `seen` is when the user was
// last on the screen, having stayed there since; 0 once they left. Kept by the browser, as the
// page may be loaded anew meanwhile. Without a store nothing opens by itself.
export interface NewProject {
  name: string;
  createdAt: string;
  seen: number;
  // Whether the server has listed it yet.
  listed?: boolean;
}

export function newProjects(store: Store | undefined): NewProject[] {
  try {
    const list: unknown = JSON.parse(store?.getItem(NEW_PROJECTS) ?? "[]");
    return Array.isArray(list) ? list.filter((p) => typeof p?.name === "string" && typeof p.createdAt === "string" && typeof p.seen === "number") : [];
  } catch {
    return [];
  }
}

function saveProjects(store: Store | undefined, list: NewProject[]): void {
  try {
    store?.setItem(NEW_PROJECTS, JSON.stringify(list));
  } catch {
    // A full or closed store only costs the opening.
  }
  for (const changed of listeners) changed();
}

// For the screen to show them: a project can be done with while nothing else changes.
const listeners = new Set<() => void>();
export function onNewProjects(changed: () => void): () => void {
  listeners.add(changed);
  return () => void listeners.delete(changed);
}
// The same value as long as nothing changed.
export function newProjectsText(store: Store | undefined): string {
  try {
    return store?.getItem(NEW_PROJECTS) ?? "";
  } catch {
    return "";
  }
}

export function addNewProject(store: Store | undefined, { name, createdAt }: Pick<Workspace, "name" | "createdAt">, now: number): void {
  saveProjects(store, [...newProjects(store).filter((p) => p.name !== name), { name, createdAt, seen: now }]);
}

// Drops what won't be opened by itself any more: sandboxes that failed, are powered off or are
// gone, also by another sandbox of the name. A list from before the creation changes nothing.
export function pruneProjects(store: Store | undefined, workspaces: Workspace[]): void {
  const list = newProjects(store);
  if (!list.length) return;
  saveProjects(
    store,
    list.flatMap((project) => {
      const workspace = workspaces.find((w) => w.name === project.name);
      if (!workspace) return project.listed ? [] : [project];
      if (workspace.createdAt !== project.createdAt) return workspace.createdAt > project.createdAt ? [] : [project];
      return workspace.phase === "Error" || workspace.powerState === "Off" ? [] : [{ ...project, listed: true }];
    }),
  );
}

export function forgetNewProject(store: Store | undefined, name: string): void {
  saveProjects(store, newProjects(store).filter((p) => p.name !== name));
}

// Whether the user is still waiting for it. A longer gap means the page was closed; browsers slow
// the timers of a tab in the background down to one a minute.
export function stayed(project: NewProject, now: number): boolean {
  return project.seen > 0 && now - project.seen < 90000;
}

// Which of the plugin's screens the address shows.
export type Place = { screenId: "workspaces" } | { screenId: "project"; name: string } | null;

export function placeOf(pathname: string, search: string): Place {
  // Paseo's address of a plugin's screen; it puts `param.` before a screen's params.
  const screen = /\/plugin\/kube-agent-workspaces\/surface\/([a-z-]+)/.exec(pathname)?.[1];
  if (screen === "workspaces") return { screenId: "workspaces" };
  return screen === "project" ? { screenId: "project", name: new URLSearchParams(search).get("param.name") ?? "" } : null;
}

// Whether the user is there to see it open: on its own page, or still on the Sandboxes screen.
export function waitsAt(at: Place, project: NewProject, now: number): boolean {
  if (at?.screenId === "project") return at.name === project.name;
  return at !== null && stayed(project, now);
}

// Called again and again: keeps up who is still waiting.
export function watchProjects(store: Store | undefined, at: Place, now: number): void {
  const list = newProjects(store);
  if (list.length) saveProjects(store, list.map((p) => ({ ...p, seen: waitsAt(at, p, now) ? now : 0 })));
}

// What is under way for a project that isn't open yet. The server says nothing of the copying
// itself, which is part of the start.
export function setupText(workspace: Workspace | undefined): string {
  if (workspace?.phase === "Running") return "Opening the project…";
  return workspace?.repository ? "Starting the sandbox and copying your code…" : "Starting the sandbox…";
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

// Empty fields are left out, so that the server's defaults apply.
export function newWorkspace(form: CreateForm, longest?: number): NewWorkspace {
  const url = form.url.trim();
  const ref = form.ref.trim();
  return {
    name: formName(form, longest),
    ...(url ? { repository: { url, ...(ref ? { ref } : {}) } } : {}),
    ...(form.profile ? { profile: form.profile } : {}),
    ...(form.storage.trim() ? { storage: sizeValue(form.storage) } : {}),
    ...(form.grants.length ? { grants: form.grants } : {}),
  };
}

// Where the sandbox cloned the repository (internal/names), else the folder named after the
// sandbox (internal/render).
export function folder(workspace: Workspace): string {
  const dir = workspace.repository && repositoryDir(workspace.repository.url);
  return `/workspace/${dir || workspace.name}`;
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
