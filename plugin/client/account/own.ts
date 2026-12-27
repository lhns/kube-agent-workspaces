// The sandbox's own logins, and what failed turns and sign-ins said about them since.
import { getPaseoClient } from "@getpaseo/plugin/client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useSyncExternalStore } from "react";
import { claudeLogin, codexFound, credentials, loginAfter, type Entry, type Found, type Login, type OwnAgent } from "./login";

export type List = (directory: string) => Promise<readonly Entry[] | null>;

// The latest turn that failed for want of a sign-in, by sandbox and agent or by account; and the
// one a sign-in has answered since. Kept while the app runs.
const failed = new Map<string, number>();
const settled = new Map<string, number>();
let version = 0;
const listeners = new Set<() => void>();
const changed = () => {
  version++;
  for (const listener of listeners) listener();
};
const subscribe = (listener: () => void) => {
  listeners.add(listener);
  return () => void listeners.delete(listener);
};
export const useSignInNews = () => useSyncExternalStore(subscribe, () => version);

export function sayFailed(key: string, at: number): void {
  if ((failed.get(key) ?? 0) >= at) return;
  failed.set(key, at);
  // Said while a chat is drawn.
  queueMicrotask(changed);
}

export function saySignedIn(key: string): void {
  settled.set(key, failed.get(key) ?? 0);
  changed();
}

// Whether a sign-in has answered the failure of that time.
export const answered = (key: string, at: number) => (settled.get(key) ?? -1) >= at;

// The login as it stands for a turn that failed at `at`, else after the latest failure.
export function loginFor(key: string, found: Found | undefined, at?: number): Login {
  const last = at ?? failed.get(key);
  return loginAfter(found, last === undefined || answered(key, last) ? undefined : last);
}

async function claude(serverId: string, list: List): Promise<Found> {
  const { directory, file } = credentials.claude;
  const [{ diagnostic }, entries] = await Promise.all([getPaseoClient(serverId).providers.diagnostic("claude"), list(directory).catch(() => null)]);
  const stored = entries?.find((entry) => entry.name === file);
  return { login: claudeLogin(diagnostic), ...(stored ? { changed: Date.parse(stored.modifiedAt) } : {}) };
}

export function useOwnLogins(serverId: string, list: List, enabled: boolean): Partial<Record<OwnAgent, Found>> & { refresh(): void } {
  const client = useQueryClient();
  // Asked again while the sandbox doesn't answer, as while it starts.
  const options = { enabled, retry: false, staleTime: 60_000, refetchInterval: (query: { state: { status: string } }) => (query.state.status === "error" ? 5000 : false) };
  const ofClaude = useQuery({ ...options, queryKey: ["kaw-login", serverId, "claude"], queryFn: () => claude(serverId, list) });
  const ofCodex = useQuery({ ...options, queryKey: ["kaw-login", serverId, "codex"], queryFn: async () => codexFound(await list(credentials.codex.directory)) });
  return {
    ...(ofClaude.data ? { claude: ofClaude.data } : {}),
    ...(ofCodex.data ? { codex: ofCodex.data } : {}),
    refresh: () => void client.invalidateQueries({ queryKey: ["kaw-login", serverId] }),
  };
}
