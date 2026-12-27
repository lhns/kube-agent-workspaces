// What our Paseo's own controls show and do with sandboxes (patches/paseo/0019, 0020, 0025): the
// list in its Hosts menu, a new one from there, starting one from its chat, and deleting one with its
// last project.
import { useQuery } from "@tanstack/react-query";
import { useEffect, useMemo, useState } from "react";
import { projectsState } from "../shared/projects";
import type { Disk, Workspace } from "./api";
import type { Theme } from "./controls";
import { api, useRefresh, useServer } from "./data";
import { NewSandboxDialog, useDeleteSandbox } from "./dialogs";
import { keptFor, menuSandboxes, type MenuSandbox } from "./model";
import { openSandboxes, store } from "./open";

// The types of our Paseo's plugin SDK, which the published one doesn't have yet.
export interface Sandboxes {
  sandboxes: MenuSandbox[];
  refresh(): void;
  show(id: string): void;
  start(id: string): Promise<void>;
  create(): void;
  manage(): void;
  deletable(ids: readonly string[]): Promise<{ id: string; label: string; kept: string }[]>;
  delete(id: string): Promise<void>;
}

export function ProvideSandboxes({ theme, provide }: { theme: Theme; provide(sandboxes: Sandboxes | null): void }) {
  // Asked when the menu opens and after a change, not every so often: mounted as long as the app runs.
  const { data, refetch } = useQuery({ queryKey: ["sandbox-menu"], queryFn: api.workspaces, retry: false });
  const state = useServer(projectsState);
  const remove = useDeleteSandbox();
  const refresh = useRefresh();
  const [creating, setCreating] = useState<{ workspaces: Workspace[]; disks: Disk[] } | null>(null);

  const source = useMemo<Sandboxes>(() => {
    const find = async (id: string) => (await api.workspaces()).find((w) => w.serverID === id);
    return {
      sandboxes: menuSandboxes(data ?? [], store()),
      refresh: () => void refetch(),
      show: (id) => openSandboxes((data ?? []).find((w) => w.serverID === id)?.name),
      start: async (id) => {
        const workspace = await find(id);
        if (!workspace) throw new Error("This sandbox no longer exists.");
        await api.patch(workspace.name, { powerState: "On" });
        await Promise.all([refetch(), refresh()]);
      },
      manage: () => openSandboxes(),
      // Without the lists there is no name to propose: the page says why.
      create: () =>
        void Promise.all([api.workspaces(), api.disks().catch(() => [])]).then(
          ([workspaces, disks]) => setCreating({ workspaces, disks }),
          () => openSandboxes(),
        ),
      deletable: async (ids) => {
        const [workspaces, { pending }, options] = await Promise.all([
          api.workspaces(),
          state({}),
          // Without them it isn't known how long a disk is kept.
          api.options().catch(() => undefined),
        ]);
        const kept = keptFor(options?.keptDiskDays);
        return workspaces
          .filter(
            (w) =>
              ids.includes(w.serverID) &&
              // Not while another project is on its way there.
              !pending.some((p) => p.serverID === w.serverID && p.state !== "done"),
          )
          .map((w) => ({ id: w.serverID, label: w.name, kept }));
      },
      delete: async (id) => {
        const workspace = await find(id);
        // Gone already is what was asked for.
        if (workspace) await remove(workspace);
      },
    };
  }, [data, refetch, state, remove, refresh]);

  useEffect(() => provide(source), [provide, source]);

  return creating ? (
    <NewSandboxDialog
      theme={theme}
      workspaces={creating.workspaces}
      disks={creating.disks}
      onCreated={openSandboxes}
      onClose={() => setCreating(null)}
    />
  ) : null;
}
