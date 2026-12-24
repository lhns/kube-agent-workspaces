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

// Each vendor's own sign-in command, unchanged: nothing else may handle the login. GitHub's is
// the image's, which also clones the repository afterwards.
export const accounts = [
  { id: "claude", name: "Claude", label: "Claude", command: "claude auth login" },
  { id: "codex", name: "Codex", label: "Codex (ChatGPT)", command: "codex login --device-auth" },
  { id: "github", name: "GitHub", label: "GitHub", command: "kaw-github-login" },
] as const;

export type Account = (typeof accounts)[number];

// What a sandbox created just now needs before an agent can work in it. With model costs there
// are models that need no sign-in.
export function nextStep(running: boolean, models: boolean): string {
  const next = running ? "Next: sign in." : "Next: sign in, once it is running.";
  return models ? `${next} OpenCode also works without signing in.` : next;
}

// What the user agrees to by signing in.
export function signInWarning(account: Account, sandbox: string): string {
  if (account.id === "github") return `An agent in ${sandbox} can then read and change every repository this sign-in covers.`;
  return `Your ${account.label} account is used only in ${sandbox}, an agent working in it could read the login, and a subscription is not counted under model costs.`;
}

export function signInTitle(account: Account): string {
  return `Sign in to ${account.name}`;
}

// What the terminal runs. Only the command's exit code is looked at. The terminal stays when
// the command ends, so that what it said can be read; Ctrl+C ends the command, not the terminal.
export function signInScript(account: Account): string {
  // GitHub's command also clones, which can fail after a sign-in that worked.
  const failed = account.id === "github" ? "That did not work: see above." : `Signing in to ${account.name} did not work.`;
  return `trap : INT
# The tab's name, again afterwards in case the command changed it.
title() { printf '\\033]0;${signInTitle(account)}\\007'; }
title
${account.command}
status=$?
title
if [ "$status" -eq 0 ]; then
  printf '\\nYou are signed in to ${account.name}. You can close this tab.\\n'
else
  printf '\\n${failed} To try again, close this tab and choose "Sign in" again.\\n'
fi
while :; do sleep 3600; done
`;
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

type Store = { getItem(key: string): string | null; setItem(key: string, value: string): void };

const UNSIGNED = "kaw-unsigned";

// Sandboxes created in this browser that no sign-in was started for yet. Kept by the browser, as
// the screen that created one may be gone. Without a store there is just no hint.
export function unsigned(store: Store | undefined): string[] {
  try {
    const names: unknown = JSON.parse(store?.getItem(UNSIGNED) ?? "[]");
    return Array.isArray(names) ? names.filter((name) => typeof name === "string") : [];
  } catch {
    return [];
  }
}

export function setUnsigned(store: Store | undefined, name: string, on: boolean): void {
  try {
    store?.setItem(UNSIGNED, JSON.stringify(toggle(unsigned(store), name, on)));
  } catch {
    // A full or closed store only costs the hint.
  }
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
