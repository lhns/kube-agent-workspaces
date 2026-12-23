import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ApiError, createApi, type Fetch } from "./api";
import { diskKey, pollInterval } from "./model";

// Relative URLs: the gateway serves the app and the API.
export const api = createApi((url, init) => (fetch as unknown as Fetch)(url, init));

// The user with their cost, and their workspaces. Asked again while the screen is open and the
// browser tab is visible.
export function useOverview(deleting: ReadonlySet<string>) {
  return useQuery({
    queryKey: ["overview"],
    queryFn: async () => {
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
            query.state.data?.disks.some((disk) => deleting.has(diskKey(disk))),
          ),
    retry: false,
  });
}

export function useOptions() {
  return useQuery({ queryKey: ["options"], queryFn: api.options, staleTime: 60000, retry: false });
}

// Waits for the new list, so that no button shows what was true before.
export function useRefresh() {
  const client = useQueryClient();
  return () => client.invalidateQueries({ queryKey: ["overview"] });
}
