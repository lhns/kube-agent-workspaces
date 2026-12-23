// What the screen shows, without React, so that it can be tested.
import type { Cost, Disk, NewWorkspace, Phase, Workspace } from "./api";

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

// Each vendor's own sign-in command, unchanged: nothing else may handle the login.
export const accounts = [
  { id: "claude", name: "Claude", label: "Claude", command: "claude auth login" },
  { id: "codex", name: "Codex", label: "Codex (ChatGPT)", command: "codex login --device-auth" },
] as const;

export type Account = (typeof accounts)[number];

// What a sandbox created just now needs before an agent can work in it. With model costs there
// are models that need no sign-in.
export function nextStep(running: boolean, models: boolean): string {
  const next = running ? "Next: sign in." : "Next: sign in, once it is running.";
  return models ? `${next} OpenCode also works without signing in.` : next;
}

export function signInTitle(account: Account): string {
  return `Sign in to ${account.name}`;
}

// What the terminal runs. Only the command's exit code is looked at. The terminal stays when
// the command ends, so that what it said can be read; Ctrl+C ends the command, not the terminal.
export function signInScript(account: Account): string {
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
  printf '\\nSigning in to ${account.name} did not work. To try again, close this tab and choose "Sign in" again.\\n'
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

// Empty fields are left out, so that the server's defaults apply.
export function newWorkspace(form: CreateForm): NewWorkspace {
  const url = form.url.trim();
  const ref = form.ref.trim();
  return {
    name: form.name.trim(),
    ...(url ? { repository: { url, ...(ref ? { ref } : {}) } } : {}),
    ...(form.profile ? { profile: form.profile } : {}),
    ...(form.storage.trim() ? { storage: sizeValue(form.storage) } : {}),
    ...(form.grants.length ? { grants: form.grants } : {}),
  };
}

// Where the sandbox cloned the repository (internal/names), else the folder named after the
// sandbox (internal/render).
export function folder(workspace: Workspace): string {
  const path = workspace.repository?.url.replace(/\/+$/, "");
  const dir = path?.slice(path.lastIndexOf("/") + 1).replace(/\.git$/, "");
  return `/workspace/${dir || workspace.name}`;
}

export function toggle(list: string[], name: string, on: boolean): string[] {
  const rest = list.filter((n) => n !== name);
  return on ? [...rest, name].sort() : rest;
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
