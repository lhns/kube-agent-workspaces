// Which accounts a sandbox can use yet: those it has a Paseo entry of.
import { getPaseoClient } from "@getpaseo/plugin/client";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import type { Account } from "../api";
import { entryId } from "./model";

// How long an account that was added may take before a restart is offered.
const patience = 20_000;
const agents = ["claude", "codex"] as const;

export function useReadyAccounts(serverId: string, accounts: readonly Account[] | undefined) {
  // The entries the accounts should have, and since when each is waited for.
  const wanted = (accounts ?? []).flatMap((account) =>
    account.phase === "Failed" ? [] : agents.filter((agent) => account.harnesses.includes(agent)).map((agent) => ({ account: account.id, entry: entryId(agent, account.id) })),
  );
  const since = useRef(new Map<string, number>());
  const [, again] = useState(0);
  const found = useQuery({
    queryKey: ["kaw-entries", serverId],
    queryFn: async () => (await getPaseoClient(serverId).providers.snapshot()).entries.map((entry) => entry.provider as string),
    enabled: wanted.length > 0,
    retry: false,
    refetchInterval: (query) => (wanted.some(({ entry }) => !query.state.data?.includes(entry)) ? 2000 : false),
  });
  const entries = found.data;
  const missing = entries ? wanted.filter(({ entry }) => !entries.includes(entry)).map(({ account }) => account) : [];
  const now = Date.now();
  for (const id of missing) if (!since.current.has(id)) since.current.set(id, now);
  for (const id of since.current.keys()) if (!missing.includes(id)) since.current.delete(id);
  const slow = [...since.current].filter(([, at]) => now - at >= patience).map(([id]) => id);
  const next = Math.min(...[...since.current.values()].map((at) => at + patience).filter((at) => at > now));
  useEffect(() => {
    if (!Number.isFinite(next)) return;
    const timer = setTimeout(() => again((n) => n + 1), next - Date.now());
    return () => clearTimeout(timer);
  }, [next]);
  const ready = entries ? wanted.filter(({ entry }) => entries.includes(entry)).map(({ account }) => account) : [];
  // As text, to say when something changed.
  return { ready: [...new Set(ready)].join(), slow: slow.join() };
}
