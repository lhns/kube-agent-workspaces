import { useQueries, useQuery, useQueryClient, type QueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import type { SandboxSetup, Setup, Workspace } from "../api";
import { api } from "../data";
import { onScreen, store } from "../open";
import { arrival, asks, drafts, type Arrival } from "./model";

// Over reloads and closed tabs, unlike the rest of what the screens remember.
declare const localStorage: Parameters<typeof drafts>[0] extends () => infer S ? S : never;
export const kept = drafts(() => (typeof localStorage === "undefined" ? undefined : localStorage));

// The user's setup. Without data: none here, or not read yet.
export function useSetup(watch = false) {
  return useQuery({
    queryKey: ["setup"],
    // `watch` is for a screen of ours, which asks nothing while it is behind another.
    queryFn: ({ client, queryKey }) => {
      const last = watch ? client.getQueryData<Setup>(queryKey) : undefined;
      return last && !onScreen() ? last : api.setup();
    },
    retry: false,
    refetchOnMount: "always",
    // A server without a setup isn't asked again.
    refetchInterval: (query) => (watch && (query.state.error as { code?: string } | null)?.code !== "not_found" ? 15000 : false),
  });
}

// What something is made of the setup: nothing is missing anywhere while it has nothing.
export const something = (setup: { files: unknown[]; script?: unknown } | undefined) => Boolean(setup && (setup.files.length || setup.script));

export function useSandboxes(every = 5000) {
  return useQuery({ queryKey: ["setup-sandboxes"], queryFn: api.workspaces, retry: false, refetchOnMount: "always", refetchInterval: every });
}

export const askedKey = (name: string) => ["setup-in", name];

const empty = (): SandboxSetup => ({ answered: false, version: "", full: false, kept: [] });

// What each sandbox that can tell says. A request that failed counts as no answer. `onOurs`: for
// one of our screens, which asks nothing while it is behind another.
export function useAsked(workspaces: readonly Workspace[], every: (said: SandboxSetup | undefined) => number | false, onOurs = false) {
  const asked = workspaces.filter(asks);
  const answers = useQueries({
    queries: asked.map((w) => ({
      queryKey: askedKey(w.name),
      queryFn: ({ client, queryKey }: { client: QueryClient; queryKey: readonly unknown[] }) => {
        const last = onOurs ? client.getQueryData<SandboxSetup>(queryKey) : undefined;
        return last && !onScreen() ? last : api.sandboxSetup(w.name).catch(empty);
      },
      retry: false,
      refetchOnMount: "always" as const,
      refetchInterval: (query: { state: { data?: SandboxSetup } }) => every(query.state.data),
    })),
  });
  return new Map(asked.flatMap((w, i) => (answers[i]?.data ? [[w.name, answers[i].data] as const] : [])));
}

// One that is just saved: watched until every running sandbox has it, or for a while.
export interface Sent {
  done: "Saved" | "Deleted";
  version: string;
  path?: string;
  at: number;
}

// `current`: the setup's version now. Once it has moved on from what was saved, nothing more is
// said of that save: no sandbox will report the old version.
export function useArrival(sent: Sent | null, workspaces: readonly Workspace[], current: string): Arrival | null {
  const reached = useRef<Sent | null>(null);
  if (sent && current === sent.version) reached.current = sent;
  const [now, setNow] = useState(Date.now);
  const [settled, setSettled] = useState<Sent | null>(null);
  const said = useAsked(sent ? workspaces : [], () => (settled === sent ? false : 1000));
  const found = sent ? arrival(sent.done, workspaces, said, sent, now - sent.at) : null;
  const waiting = found?.waiting;
  useEffect(() => {
    if (waiting === false) setSettled(sent);
    if (!waiting) return;
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [waiting, sent]);
  return sent && reached.current === sent && current !== sent.version ? null : found;
}

export function useSetupRefresh() {
  const client = useQueryClient();
  return () => Promise.all(["setup", "setup-sandboxes", "setup-in"].map((key) => client.invalidateQueries({ queryKey: [key] })));
}

// The sandboxes this tab switched the setup off in, which say that once.
const OFF = "kaw-setup-off";
export function switchedOff(): string[] {
  try {
    return JSON.parse(store()?.getItem(OFF) ?? "[]") as string[];
  } catch {
    return [];
  }
}
export function rememberSwitch(name: string, on: boolean): void {
  const others = switchedOff().filter((n) => n !== name);
  store()?.setItem(OFF, JSON.stringify(on ? others : [...others, name]));
}
