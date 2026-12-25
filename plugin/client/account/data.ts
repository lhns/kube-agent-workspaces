import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useSyncExternalStore } from "react";
import { api } from "../data";
import { restarter } from "./model";

export const restart = restarter(api, (ms) => new Promise((resolve) => setTimeout(resolve, ms)));

export function useRestarting(name: string) {
  return useSyncExternalStore(restart.subscribe, () => restart.state(name));
}

// Without accounts, or with a gateway from before them, everything stays as it was.
export function useAccounts(enabled = true, watch = false) {
  return useQuery({
    queryKey: ["accounts"],
    queryFn: api.accounts,
    enabled,
    retry: false,
    refetchInterval: (query) => (!query.state.data?.enabled ? false : query.state.data.accounts.some((a) => a.phase === "Pending") || watch ? 3000 : 30000),
  });
}

export function useRefreshAccounts() {
  const client = useQueryClient();
  return () => client.invalidateQueries({ queryKey: ["accounts"] });
}
