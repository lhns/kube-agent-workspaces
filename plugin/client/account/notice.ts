// What the chat says in place of a failed turn's error, or above the message box before a message
// would fail. No React, so that node can test it.
import type { Account, Accounts } from "../api";
import { isAuthError, services, type Login, type OwnAgent } from "./login.ts";

export type Target = { agent: OwnAgent; kind: "own" } | { agent: OwnAgent; kind: "account"; id: string };

export interface Notice {
  title: string;
  // What an older error still says, without buttons.
  past: string;
  hint?: string;
  // What is offered, the first as the main button.
  actions: ({ kind: "sign-in" } | { kind: "renew" | "key"; account: Account } | { kind: "restart" })[];
  // Another account can be chosen instead.
  choose: boolean;
  // The message can be sent again, with this account if not with the chat's own.
  resend?: { account?: string };
}

export interface Situation {
  data: Pick<Accounts, "accounts" | "signIn">;
  sandbox: string;
  // The sandbox's own login, after failed turns.
  login: Login;
  restarting: boolean;
  // The accounts whose entry the sandbox has, so that they can be used there.
  ready: ReadonlySet<string>;
  // Waiting for an entry has taken longer than it should.
  slow: boolean;
  // The accounts signed in to again since the failed turn.
  renewed: ReadonlySet<string>;
}

export interface Failed {
  error: string;
  at: number;
}

// In a chat whose account was removed, whatever its last turn failed with: it can go on with
// another one only. OpenCode's error of an older turn says it by itself.
export const removedNotice: Notice = { title: "This account was removed.", past: "This account was removed.", actions: [], choose: true };
export const wasRemoved = (error: string) => /^\[System Error\] Model unavailable: kaw-a[0-9a-f]{12}\//.test(error);

const kept = "Your message is kept and can be sent again after you sign in.";

export function signInNotice(target: Target, at: Situation, failed?: Failed): Notice | null {
  const { agent } = target;
  const service = services[agent];
  if (failed && !isAuthError(agent, failed.error)) return null;
  // An older failed turn: the chat may be on another account since, so it says no more.
  const past = `${service} wasn't signed in.`;
  const signedIn = (account?: string): Notice => ({ title: `You're signed in to ${service} now.`, past, actions: [], choose: false, resend: account ? { account } : {} });

  if (target.kind === "account") {
    const account = at.data.accounts.find((a) => a.id === target.id);
    if (!account) return removedNotice;
    if (!failed && account.phase !== "Failed") return null;
    if (failed && at.renewed.has(account.id)) return signedIn();
    const subscription = account.provider === "claude";
    const title = `${service} no longer accepts the ${subscription ? "sign-in" : "key"} of ${account.label}.`;
    const action = subscription && at.data.signIn?.includes(account.provider) ? "renew" : "key";
    return { title, past, actions: [{ kind: action, account }], choose: true };
  }

  if (!failed && at.login !== "out") return null;
  if (failed) {
    if (at.login === "in") return signedIn();
    // An account added since, as with the button here.
    const added = at.data.accounts.filter((a) => a.harnesses.includes(agent) && Date.parse(a.createdAt) > failed.at).at(-1);
    if (added) return at.ready.has(added.id) ? signedIn(added.id) : { ...waiting(added, at), past, choose: false };
  }
  return {
    title: `You're not signed in to ${service}.`,
    past,
    hint: failed ? kept : "Your message stays here until you sign in.",
    actions: [{ kind: "sign-in" }],
    choose: true,
  };
}

// An account that was added and has no entry in the sandbox yet. The sandbox gets it by itself;
// where that takes long, a restart does it.
export function waiting(account: Account, at: Pick<Situation, "sandbox" | "restarting" | "slow">): Pick<Notice, "title" | "hint" | "actions"> {
  if (at.restarting) return { title: `Restarting ${at.sandbox}…`, actions: [] };
  if (!at.slow) return { title: `Getting ${account.label} ready…`, actions: [] };
  return {
    title: `${account.label} isn't ready in ${at.sandbox} yet.`,
    hint: "A restart helps. Agents running in it are interrupted.",
    actions: [{ kind: "restart" }],
  };
}

// In place of the models where the user has no account for an agent and the sandbox no login.
export function emptyState(agent: OwnAgent, data: Pick<Accounts, "accounts" | "signIn">, login: Login) {
  if (login !== "out" || data.accounts.some((a) => a.harnesses.includes(agent))) return null;
  const service = services[agent];
  return {
    text: `No ${service} account yet.`,
    button: `Sign in with ${service}`,
    // ChatGPT has no accounts yet: its sign-in is the sandbox's own.
    hint: agent === "claude" ? "Once, for all your sandboxes." : "For this sandbox.",
  };
}

// What the administrator's models are called: their vendor's name where all are of one, the
// model's where there is one.
export function providedLabel(models: readonly string[], vendors: readonly { id: string; label: string }[]): string {
  const names = [...new Set(models)];
  const vendor = vendors.find((v) => names.length > 0 && names.every((name) => `${name.toLowerCase()}-`.startsWith(`${v.id}-`)));
  const name = vendor?.label ?? (names.length === 1 ? names[0] : undefined);
  return name ? `Provided: ${name}` : "Provided";
}
