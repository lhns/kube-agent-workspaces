// The model picker of a sandbox by account, and what its chats say about signing in. Our Paseo
// mounts this once for each sandbox reached through this server (patches/paseo/0013 and 0022),
// apart from any chat; it draws the dialogs they ask for.
import type { PluginHostProps } from "@getpaseo/plugin/client";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { api } from "../data";
import { openAccounts, store } from "../open";
import { SignInDialog } from "../signin/dialog";
import { accounts as signIns } from "../signin/signin";
import { AddAccountDialog } from "./add";
import { restart, useAccounts, useRestarting } from "./data";
import { hasOwnLogin, isAuthError, services, type OwnAgent } from "./login";
import { addableAgents, defaultName, entryId, inAgent, OWN, pendingSignIn, placeOfModel, unusableHint, type PendingSignIn, type Place } from "./model";
import { emptyState, providedLabel, removedNotice, signInNotice, waiting, wasRemoved, type Failed, type Notice, type Target } from "./notice";
import { answered, loginFor, sayFailed, saySignedIn, useOwnLogins, useSignInNews, type List } from "./own";
import { useReadyAccounts } from "./ready";
import { AccountSignIn } from "./sign-in";

interface Action {
  label: string;
  run(): void;
}
type PickerAccount = Place["account"] & { action?: Action };

// What Paseo's patches pass, which the plugin SDK's types don't have.
export interface PickerAccounts {
  of(providerId: string, modelId: string | null): (Omit<Place, "account"> & { account: PickerAccount }) | null;
  add: { label: string; agentIds: readonly string[]; run(agentId: string): void };
  manage: Action;
  pending(agentId: string, present: readonly string[]): PickerAccount[];
  empty(agentId: string): { text: string; hint: string; button: Action } | null;
  hint(agentId: string): string | null;
  provided(models: readonly string[]): string;
  refresh(): void;
  last(agentId: string): string | undefined;
  used(agentId: string, accountId: string): void;
  notice(providerId: string, modelId: string | null, failed?: Failed & { latest: boolean }): SaidNotice | null;
  text: { agent: string; account: string; switching: string };
}

export interface SaidNotice {
  title: string;
  past: string;
  hint?: string;
  actions: (Action & { id: string })[];
  choose?: string;
  resend?: { label: string; switchTo?: { provider: string; model: string } };
}

export type PickerProps = PluginHostProps & {
  onAccounts(accounts: PickerAccounts | null): void;
  list: List;
};

declare const localStorage: { getItem(key: string): string | null; setItem(key: string, value: string): void } | undefined;
const lastKey = (agent: string) => `kaw-last-account ${agent}`;

export function ModelAccounts({ theme, host, layout, onAccounts, list }: PickerProps) {
  const web = layout.platform === "web";
  const sandboxes = useQuery({ queryKey: ["sandboxes"], queryFn: api.workspaces, enabled: web, retry: false });
  // Only the user's sandboxes, which the user API lists.
  const sandbox = sandboxes.data?.find((w) => w.serverID === host.id);
  const found = useAccounts(Boolean(sandbox));
  const data = sandbox && found.data?.enabled ? found.data : null;
  const logins = useOwnLogins(host.id, list, Boolean(data));
  const { ready, slow } = useReadyAccounts(host.id, data?.accounts);
  const restarting = Boolean(useRestarting(sandbox?.name ?? ""));
  const news = useSignInNews();
  // Also open for a sign-in that was under way when the page went.
  const [left] = useState(() => pendingSignIn(store(), host.id));
  const [adding, setAdding] = useState<string | null>(() => (left && !left.account ? "" : null));
  const [central, setCentral] = useState<PendingSignIn | null>(() => (left?.account ? left : null));
  const [signingIn, setSigningIn] = useState<(typeof signIns)[number] | null>(null);
  // A sandbox made after the list was read.
  const unknown = web && sandboxes.data !== undefined && !sandbox;
  useEffect(() => {
    if (unknown) void sandboxes.refetch();
  }, [unknown]);

  // Since when something is known that the list of accounts may be older than: an entry of an
  // account that isn't in it, or a refusal. The list is read again before that is said of it.
  const doubts = useRef(new Map<string, number>());
  const readSince = (doubt: string) => {
    const at = doubts.current.get(doubt);
    if (at !== undefined) return found.dataUpdatedAt > at;
    doubts.current.set(doubt, Date.now());
    // Asked while the picker or a chat is drawn.
    queueMicrotask(() => void found.refetch());
    return false;
  };

  const own = (agent: OwnAgent) => `${host.id} ${agent}`;
  const loginOf = (agent: OwnAgent, at?: number) => loginFor(own(agent), logins[agent], at);

  useEffect(() => {
    if (!data || !sandbox) return onAccounts(null);
    const name = sandbox.name;
    const isReady = new Set(ready.split(",").filter(Boolean));
    const isSlow = new Set(slow.split(",").filter(Boolean));
    const restartNow = () => void restart.run(name).catch(() => {});

    const signIn = (agent: OwnAgent) => {
      if (agent !== "claude") return setSigningIn(signIns.find((s) => s.id === agent)!);
      // Once for all sandboxes, where the platform can; else the account is added by hand.
      if (!data.signIn?.includes("claude")) return setAdding("claude");
      setCentral({ at: host.id, provider: "claude", label: defaultName({ label: "Claude" }, data.accounts) });
    };

    const action = (agent: OwnAgent, what: Notice["actions"][number]): Action & { id: string } => {
      if (what.kind === "sign-in") return { id: what.kind, label: `Sign in with ${services[agent]}`, run: () => signIn(agent) };
      if (what.kind === "restart") return { id: what.kind, label: `Restart ${name}`, run: restartNow };
      if (what.kind === "key") return { id: what.kind, label: "Replace the key", run: openAccounts };
      const { account } = what;
      return { id: what.kind, label: "Sign in again", run: () => setCentral({ at: host.id, provider: account.provider, label: account.label, account: account.id }) };
    };

    onAccounts({
      of(providerId, modelId) {
        const place = placeOfModel(data.accounts, providerId, modelId, readSince);
        const agent = place?.agent.id;
        if (!place || place.account.id !== OWN.id || !agent || !hasOwnLogin(agent)) return place;
        const login = loginOf(agent);
        if (login === "in") return place;
        if (login === "unknown") return { ...place, account: { ...place.account, unnamed: true } };
        return {
          ...place,
          account: {
            ...place.account,
            absent: true,
            name: "Not signed in",
            note: `This sandbox isn't signed in to ${services[agent]}.`,
            action: { label: `Sign in with ${services[agent]}`, run: () => signIn(agent) },
          },
        };
      },
      add: { label: "+ Add account", agentIds: addableAgents(data.providers), run: setAdding },
      manage: { label: "Manage accounts", run: openAccounts },
      pending(agentId, present) {
        return data.accounts.flatMap((account, index) => {
          if (!account.harnesses.includes(agentId) || present.includes(account.id)) return [];
          if (account.phase !== "Failed" && isReady.has(inAgent(agentId, account.id))) return [];
          if (account.phase === "Failed") {
            return [{ id: account.id, label: account.label, order: index, note: account.message || "This account can't be used." }];
          }
          const said = waiting(account, { sandbox: name, restarting, slow: isSlow.has(inAgent(agentId, account.id)) });
          const restartAction = said.actions[0] ? { action: { label: `Restart ${name}`, run: restartNow } } : {};
          return [{ id: account.id, label: account.label, order: index, note: said.title, ...restartAction }];
        });
      },
      empty(agentId) {
        if (!hasOwnLogin(agentId)) return null;
        const state = emptyState(agentId, data, loginOf(agentId));
        return state && { text: state.text, hint: state.hint, button: { label: state.button, run: () => signIn(agentId) } };
      },
      hint: (agentId) => unusableHint(data.accounts, agentId),
      provided: (models) => providedLabel(models, data.providers),
      refresh: () => {
        logins.refresh();
        void found.refetch();
      },
      last: (agentId) => localStorage?.getItem(lastKey(agentId)) ?? undefined,
      used: (agentId, accountId) => localStorage?.setItem(lastKey(agentId), accountId),
      notice(providerId, modelId, failed) {
        const place = placeOfModel(data.accounts, providerId, modelId, readSince);
        const agent = place?.agent.id;
        if (failed && !failed.latest && wasRemoved(failed.error)) return { title: removedNotice.past, past: removedNotice.past, actions: [] };
        if (place?.account.removed && (!failed || failed.latest)) {
          return { title: removedNotice.title, past: removedNotice.past, actions: [], choose: "Choose another account" };
        }
        if (!place || !agent || !hasOwnLogin(agent)) return null;
        // Of an older turn it only says what happened, whatever the chat is on now.
        if (failed && !failed.latest) {
          const past = `${services[agent]} wasn't signed in.`;
          return isAuthError(agent, failed.error) ? { title: past, past, actions: [] } : null;
        }
        // The administrator's models are not the user's to sign in to.
        if (place.account.provided) return null;
        // It may be new, or gone since the list was read: nothing is said until that is known.
        if (place.account.unnamed) return null;
        if (failed && isAuthError(agent, failed.error) && place.account.id !== OWN.id && !readSince(`${place.account.id} ${failed.at}`)) return null;
        const target: Target = place.account.id === OWN.id ? { agent, kind: "own" } : { agent, kind: "account", id: place.account.id };
        const key = target.kind === "own" ? own(agent) : target.id;
        if (failed && isAuthError(agent, failed.error)) sayFailed(key, failed.at);
        const renewed = new Set(target.kind === "account" && failed && answered(key, failed.at) ? [key] : []);
        const said = signInNotice(
          target,
          { data, sandbox: name, login: loginOf(agent, failed?.at), restarting, ready: new Set(data.accounts.filter((a) => isReady.has(inAgent(agent, a.id))).map((a) => a.id)), slow: data.accounts.some((a) => isSlow.has(inAgent(agent, a.id))), renewed },
          failed,
        );
        if (!said) return null;
        const resend = said.resend;
        const account = resend?.account ? data.accounts.find((a) => a.id === resend.account) : undefined;
        const model = account && (modelId && account.models.includes(modelId) ? modelId : account.models[0]);
        return {
          title: said.title,
          past: said.past,
          ...(said.hint ? { hint: said.hint } : {}),
          actions: said.actions.map((what) => action(agent, what)),
          ...(said.choose ? { choose: "Choose another account" } : {}),
          ...(resend ? { resend: { label: account ? `Send again with ${account.label}` : "Send again", ...(account && model ? { switchTo: { provider: entryId(agent, account.id), model } } : {}) } } : {}),
        };
      },
      text: { agent: "Agent", account: "Account", switching: "It gets only part of this chat's history." },
    });
  }, [data, found.dataUpdatedAt, onAccounts, logins.claude, logins.codex, ready, slow, restarting, news, sandbox?.name]);

  if (!sandbox) return null;
  const signedIn = (key: string) => {
    saySignedIn(key);
    logins.refresh();
  };
  return (
    <>
      {adding !== null && data ? <AddAccountDialog theme={theme} accounts={data} agent={adding} sandbox={sandbox} at={host.id} onClose={() => setAdding(null)} /> : null}
      {central ? (
        <AccountSignIn
          theme={theme}
          pending={central}
          sandbox={sandbox}
          onSignedIn={() => central.account && signedIn(central.account)}
          onClose={() => setCentral(null)}
        />
      ) : null}
      {signingIn ? (
        <SignInDialog
          key={signingIn.id}
          theme={theme}
          serverId={host.id}
          name={sandbox.name}
          account={signingIn}
          costs={Boolean(sandbox.cost)}
          onDone={() => {
            signedIn(own(signingIn.id));
            setSigningIn(null);
          }}
          onClose={() => setSigningIn(null)}
        />
      ) : null}
    </>
  );
}
