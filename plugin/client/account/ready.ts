// Which accounts a sandbox can use yet, by agent: Claude Code and Codex have an entry of Paseo's
// for each, OpenCode and omp its models in their one.
import { getPaseoClient } from "@getpaseo/plugin/client";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import type { Account } from "../api";
import { accountsIn, inAgent } from "./model";

// How long an account that was added may take before a restart is offered.
const patience = 20_000;

export function useReadyAccounts(serverId: string, accounts: readonly Account[] | undefined) {
  // What the sandbox should have, and since when each is waited for.
  const wanted = (accounts ?? []).flatMap((account) => (account.phase === "Failed" ? [] : account.harnesses.map((agent) => inAgent(agent, account.id))));
  const since = useRef(new Map<string, number>());
  const [, again] = useState(0);
  const found = useQuery({
    queryKey: ["kaw-entries", serverId],
    queryFn: async () => accountsIn((await getPaseoClient(serverId).providers.snapshot()).entries),
    enabled: wanted.length > 0,
    retry: false,
    refetchInterval: (query) => (wanted.some((one) => !query.state.data?.includes(one)) ? 2000 : false),
  });
  const there = found.data;
  const missing = there ? wanted.filter((one) => !there.includes(one)) : [];
  const now = Date.now();
  for (const one of missing) if (!since.current.has(one)) since.current.set(one, now);
  for (const one of since.current.keys()) if (!missing.includes(one)) since.current.delete(one);
  const slow = [...since.current].filter(([, at]) => now - at >= patience).map(([one]) => one);
  const next = Math.min(...[...since.current.values()].map((at) => at + patience).filter((at) => at > now));
  useEffect(() => {
    if (!Number.isFinite(next)) return;
    const timer = setTimeout(() => again((n) => n + 1), next - Date.now());
    return () => clearTimeout(timer);
  }, [next]);
  // As text, to say when something changed.
  return { ready: there ? wanted.filter((one) => there.includes(one)).join() : "", slow: slow.join() };
}
