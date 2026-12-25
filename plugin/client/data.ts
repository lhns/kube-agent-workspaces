import { useRpc } from "@getpaseo/plugin/client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { projectsState } from "../shared/projects";
import { ApiError, createApi, type Fetch } from "./api";
import { diskKey, isDeleting, pollInterval } from "./model";
import { onScreen, store } from "./open";

// Relative URLs: the gateway serves the app and the API.
export const api = createApi((url, init) => (fetch as unknown as Fetch)(url, init));

interface Overview {
  me: Awaited<ReturnType<typeof api.me>>;
  workspaces: Awaited<ReturnType<typeof api.workspaces>>;
  disks: Awaited<ReturnType<typeof api.disks>>;
}

// The user with their cost, and their workspaces. Asked again while the screen is open and the
// browser tab is visible.
export function useOverview(deleting: ReadonlySet<string>) {
  return useQuery<Overview>({
    queryKey: ["overview"],
    queryFn: async ({ client, queryKey }) => {
      // Paseo can keep a copy of the screen alive behind another page, which then asks for nobody.
      const last = client.getQueryData<Overview>(queryKey);
      if (last && !onScreen()) return last;
      // Without the disks rather than without the page: during an update the gateway may not
      // know them yet.
      const [me, workspaces, disks] = await Promise.all([api.me(), api.workspaces(), api.disks().catch(() => [])]);
      return { me, workspaces, disks };
    },
    refetchInterval: (query) =>
      query.state.error instanceof ApiError && query.state.error.signedOut
        ? false
        : pollInterval(
            query.state.data?.workspaces,
            query.state.data?.disks.some((disk) => deleting.has(diskKey(disk))) ||
              query.state.data?.workspaces.some((workspace) => isDeleting(store(), workspace)),
          ),
    retry: false,
  });
}

// The projects being set up and those each sandbox held when last looked at, as the plugin's
// server half has them (ADR 0034). `idle`: how often while none is being set up.
export function useProjectsState(idle = 30000) {
  const state = useRpc(projectsState);
  return useQuery({
    queryKey: ["projects"],
    queryFn: () => state({}),
    refetchInterval: (query) => (query.state.data?.pending.some((p) => p.state !== "done") ? 2000 : idle),
    retry: false,
  });
}

export function useOptions() {
  return useQuery({ queryKey: ["options"], queryFn: api.options, staleTime: 60000, retry: false });
}

// Waits for the new lists, so that no button shows what was true before.
export function useRefresh() {
  const client = useQueryClient();
  return () => Promise.all(["overview", "projects", "new-project"].map((key) => client.invalidateQueries({ queryKey: [key] })));
}
