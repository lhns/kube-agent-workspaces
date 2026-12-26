// What the picker and the Accounts settings make of the accounts, without React.
import type { Account, SignInFor, Vendor, Workspace } from "../api";
import type { Store } from "../signin/signin";

export const agentNames: Record<string, string> = { claude: "Claude", codex: "Codex", opencode: "OpenCode", omp: "Oh My Pi" };

// OpenCode and omp hold every account's models in one entry, told apart by what their ids start with.
const prefixed = ["opencode", "omp"];

export interface Place {
  agent: { id: string; label: string };
  account: { id: string; label: string; order: number; note?: string; name?: string; absent?: boolean; unnamed?: boolean; provided?: boolean; removed?: boolean };
  // The model without what tells the accounts apart.
  model: string;
}

// The names image/litellm-setup.js gives Paseo's entries and OpenCode's providers of an account.
export const entryId = (agent: string, accountId: string) => `kaw-${agent}-${accountId.toLowerCase().replace(/[^a-z0-9]+/g, "-")}`;

// An account in an agent, as text.
export const inAgent = (agent: string, accountId: string) => `${agent} ${accountId}`;

// The accounts that a sandbox's entries hold, each in its agent.
export function accountsIn(entries: readonly { provider: string; models?: readonly { id: string }[] }[]): string[] {
  return entries.flatMap(({ provider, models }) => {
    const [, agent, id] = /^kaw-(claude|codex)-(a[0-9a-f]{12})$/.exec(provider) ?? [];
    if (agent && id) return [inAgent(agent, id)];
    if (!prefixed.includes(provider)) return [];
    const ids = (models ?? []).flatMap((m) => /^kaw-(a[0-9a-f]{12})\//.exec(m.id)?.[1] ?? []);
    return [...new Set(ids)].map((one) => inAgent(provider, one));
  });
}

// The user's accounts come first, then the administrator's models, then the sandbox's own login.
export const OWN = { id: "own", label: "This sandbox", order: 2000 };
const SHARED = { id: "shared", label: "Provided", order: 1000, provided: true };

// An account's place among its agent's: in the order they were added.
function placed(account: Account, index: number): Place["account"] {
  const note = account.phase === "Failed" ? account.message || "This account can't be used." : undefined;
  return { id: account.id, label: account.label, order: index, ...(note ? { note } : {}) };
}

// Of a chat that used it; the sandbox itself loses its entry within seconds.
const removed = (id: string): Place["account"] => ({ id, label: "Removed account", name: "Removed account", order: 900, note: "This account was removed.", absent: true, removed: true });
// Its entry is there before the list of accounts was read again: it may be new.
const unread = (id: string): Place["account"] => ({ id, label: "New account", order: 900, unnamed: true });

// Which agent and account an entry's model belongs to; null: the entry is none of ours to group.
// `gone` says whether an account that isn't listed was removed.
export function placeOfModel(accounts: readonly Account[], providerId: string, modelId: string | null, gone: (id: string) => boolean = () => true): Place | null {
  const missing = (id: string) => (gone(id) ? removed(id) : unread(id));
  const find = (matches: (account: Account) => boolean) => {
    const index = accounts.findIndex(matches);
    return index < 0 ? undefined : placed(accounts[index]!, index);
  };
  const at = (agent: string, account: Place["account"], model: string) => ({ agent: { id: agent, label: agentNames[agent]! }, account, model });
  if (Object.hasOwn(agentNames, providerId)) {
    const slash = prefixed.includes(providerId) ? (modelId?.indexOf("/") ?? -1) : -1;
    if (slash < 0) return at(providerId, OWN, modelId ?? "");
    const prefix = modelId!.slice(0, slash);
    const model = modelId!.slice(slash + 1);
    if (prefix === "litellm") return at(providerId, SHARED, model);
    if (!/^kaw-a[0-9a-f]{12}$/.test(prefix)) return at(providerId, OWN, model);
    return at(providerId, find((a) => `kaw-${a.id}` === prefix) ?? missing(prefix.slice(4)), model);
  }
  const [, agent, rest] = /^kaw-(claude|codex)-(.+)$/.exec(providerId) ?? [];
  if (!agent || !rest) return null;
  const account = find((a) => entryId(agent, a.id) === providerId);
  return at(agent, account ?? (/^a[0-9a-f]{12}$/.test(rest) ? missing(rest) : SHARED), modelId ?? "");
}

// The agents a new account can be offered in by any vendor.
export function addableAgents(vendors: readonly Vendor[]): string[] {
  return [...new Set(vendors.flatMap((v) => v.harnesses))];
}

// The vendors whose accounts can be added from an agent's picker: at OpenCode and Oh My Pi only
// those that work there, which a subscription of Claude doesn't.
export function vendorsFor(vendors: readonly Vendor[], agent: string | undefined): Vendor[] {
  return vendors.filter((v) => !agent || !prefixed.includes(agent) || v.harnesses.includes(agent));
}

// Why an account the user has is not among an agent's.
export function unusableHint(accounts: readonly Pick<Account, "provider">[], agent: string): string | null {
  if (agent === "claude" || !accounts.some((a) => a.provider === "claude")) return null;
  return "Claude subscriptions only work in Claude. Add an API key to use other models here.";
}

// The vendor whose account an agent asks for first.
export function firstVendor(vendors: readonly Vendor[], agent: string | undefined): Vendor | undefined {
  return vendors.find((v) => agent && v.defaultHarnesses.includes(agent)) ?? vendors[0];
}

// "Claude", "Claude 2": the next one free.
export function defaultName(vendor: Pick<Vendor, "label">, accounts: readonly Pick<Account, "label">[]): string {
  const base = vendor.label;
  const taken = new Set(accounts.map((a) => a.label));
  for (let n = 1; ; n++) {
    const name = n === 1 ? base : `${base} ${n}`;
    if (!taken.has(name)) return name;
  }
}

// What an account has used since it was added. Of a subscription it is what that would have cost
// by use, which nobody pays, and mustn't read like a price.
export function spentText(account: Pick<Account, "billing" | "cost">, vendor: string): { text: string; note?: string } {
  // Not read yet, which is not the same as nothing.
  if (!account.cost) return { text: "What it has used isn't known yet." };
  const spend = Number(account.cost.spend);
  if (!(spend > 0)) return { text: "Not used yet" };
  const amount = spend < 0.01 ? "less than $0.01" : `$${spend.toFixed(2)}`;
  if (account.billing !== "plan") return { text: `Used so far: ${amount}, billed by ${vendor}` };
  return {
    text: `Used so far: worth ${spend < 0.01 ? "" : "about "}${amount}.`,
    note: "Covered by your subscription, nothing extra to pay.",
  };
}

export function agentList(agents: readonly string[]): string {
  return agents.map((id) => agentNames[id] ?? id).join(", ");
}

export type Restarting = "stopping" | "starting";

export interface RestartApi {
  patch(name: string, change: { powerState: "On" | "Off" }): Promise<unknown>;
  workspaces(): Promise<Pick<Workspace, "name" | "phase">[]>;
}

// A stop and a start, which the API has no one request for. Kept here, not in a dialog: the
// sandbox whose chat asked for it goes offline meanwhile.
export function restarter(api: RestartApi, pause: (ms: number) => Promise<unknown>) {
  const under = new Map<string, Restarting>();
  const listeners = new Set<() => void>();
  const say = (name: string, state: Restarting | undefined) => {
    if (state) under.set(name, state);
    else under.delete(name);
    for (const changed of listeners) changed();
  };
  const until = async (name: string, phase: string) => {
    for (let look = 0; look < 90; look++) {
      await pause(2000);
      // A look that fails is one of many.
      const list = await api.workspaces().catch(() => undefined);
      if (list?.find((w) => w.name === name)?.phase === phase) return;
    }
    throw new Error(`${name} is taking long to restart. Look on the Sandboxes screen.`);
  };
  return {
    state: (name: string) => under.get(name),
    subscribe(changed: () => void) {
      listeners.add(changed);
      return () => void listeners.delete(changed);
    },
    async run(name: string): Promise<void> {
      if (under.has(name)) return;
      try {
        say(name, "stopping");
        await api.patch(name, { powerState: "Off" });
        await until(name, "Off");
        say(name, "starting");
        await api.patch(name, { powerState: "On" });
        await until(name, "Running");
      } finally {
        say(name, undefined);
      }
    },
  };
}

// The sign-in under way to an account, kept in the browser: a phone may drop the page while its
// user is away getting the code, and the dialog comes back where it was opened.
export interface PendingSignIn {
  // The server id of the sandbox whose chat has the dialog, or "accounts".
  at: string;
  provider: string;
  // The account's name.
  label: string;
  // The account to get a new token; without it a new one is made.
  account?: string;
  // Once it has started.
  id?: string;
}

const pendingKey = "kaw-account-sign-in";

export function pendingSignIn(store: Store | undefined, at: string): PendingSignIn | undefined {
  try {
    const value = JSON.parse(store?.getItem(pendingKey) || "null") as PendingSignIn | null;
    return value?.at === at && typeof value.provider === "string" && typeof value.label === "string" ? value : undefined;
  } catch {
    return undefined;
  }
}

export function keepSignIn(store: Store | undefined, pending: PendingSignIn | undefined): void {
  try {
    store?.setItem(pendingKey, pending ? JSON.stringify(pending) : "");
  } catch {
    // A full or closed store only costs taking it up again.
  }
}

export function signInFor({ provider, label, account }: PendingSignIn): SignInFor {
  if (account) return { provider, account };
  // A GitHub account is named after its login.
  return provider === "github" ? { provider } : { provider, label };
}
