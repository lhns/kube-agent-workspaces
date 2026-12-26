// What our Paseo (patches/paseo/0015) mounts once, apart from any screen: it says where new
// projects go, which makes Paseo's "Add project" sheet ours, and what its Hosts menu and its
// dialog for removing a project know of sandboxes (./sandboxes).
import { type PluginHostProps } from "@getpaseo/plugin/client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, type ComponentType } from "react";
import { checkProject, placeFor, projectsAdd, projectsState, repositoryName } from "../shared/projects";
import { ApiError, type Change, type Workspace } from "./api";
import { message, type Theme } from "./controls";
import { api, useOptions, useProjectsState, useServer } from "./data";
import { SandboxFields } from "./dialogs";
import { ProvideSandboxes, type Sandboxes } from "./sandboxes";
import { defaultOptions, isDeleting, isOpen, lookText, newWorkspace, sandboxName, serverOf, sharedText, type SandboxOptions } from "./model";
import { hideSandbox, lendOpen, openProjectPage, store } from "./open";

// The types of our Paseo's plugin SDK, which the published one doesn't have yet.
interface Input {
  sandbox: string | null;
  name: string;
  url?: string;
  branch?: string;
  options?: unknown;
}

interface OptionsProps extends PluginHostProps {
  value: unknown;
  onChange(value: unknown): void;
}

export interface Source {
  sandboxes: { id: string; label: string; stopped: boolean }[];
  // The sheet opened: what it shows is to be current.
  opened(): void;
  newName(project: string): string;
  NewOptions: ComponentType<OptionsProps>;
  note(sandbox: string | null, url?: string): string;
  look(url: string): Promise<{ text: string; refused: boolean } | null>;
  check(input: Input): string | null;
  submit(input: Input): Promise<{ error: string; sandbox?: string } | null>;
}

export interface NewProjectProps extends PluginHostProps {
  open(sandbox?: string): void;
  provide(source: Source | null): void;
  // From patches/paseo/0019 on.
  provideSandboxes?(sandboxes: Sandboxes | null): void;
}

export function NewProject({ theme, layout, open, provide, provideSandboxes }: NewProjectProps) {
  lendOpen(open);
  // The API is on the origin of the web app; the desktop and phone apps have none.
  if (layout.platform !== "web") return null;
  return (
    <>
      <Provide provide={provide} />
      {provideSandboxes ? <ProvideSandboxes theme={theme} provide={provideSandboxes} /> : null}
    </>
  );
}

async function look(url: string) {
  // Not half an address.
  if (checkProject({ kind: "clone", name: "", url })) return null;
  try {
    return lookText(await api.checkGit(url.trim()));
  } catch (error) {
    // An address the server refuses says why. Anything else: creating will tell.
    return error instanceof ApiError && error.code === "invalid" ? { text: error.message, refused: true } : null;
  }
}

// Addresses the sheet was told it can't create from: it asks for their note all the same.
const refused = new Set<string>();

function NewOptions({ theme, value, onChange }: OptionsProps) {
  const options = useOptions();
  if (!options.data) return null;
  return <SandboxFields theme={theme} options={options.data} value={(value as SandboxOptions | undefined) ?? defaultOptions} onChange={onChange} />;
}

function Provide({ provide }: { provide: NewProjectProps["provide"] }) {
  const queries = useQueryClient();
  const add = useServer(projectsAdd);
  // Asked when the sheet opens and after a change, not every so often: mounted as long as the app runs.
  const { data, refetch } = useQuery({
    queryKey: ["new-project"],
    queryFn: async () => {
      const [me, workspaces, disks, options] = await Promise.all([
        api.me(),
        api.workspaces(),
        api.disks().catch(() => []),
        api.options().catch(() => undefined),
      ]);
      return { costs: Boolean(me.cost), workspaces, disks, longest: options?.maxNameLength };
    },
    retry: false,
  });
  const projects = useProjectsState().data;
  const offered = (data?.workspaces ?? [])
    .filter((w) => w.phase !== "Error" && !isDeleting(store(), w))
    .sort((a, b) => a.name.localeCompare(b.name));

  const source = useMemo<Source>(() => {
    const find = (id: string) => offered.find((w) => w.serverID === id);
    const newName = (project: string) => sandboxName(project, [...(data?.workspaces ?? []), ...(data?.disks ?? [])], data?.longest);
    const projectName = (input: Input) => input.name.trim() || repositoryName(input.url ?? "");
    const kind = (input: Input) => (input.url === undefined ? "folder" : "clone");

    const check = (input: Input) => {
      const asked = { kind: kind(input), name: input.name, url: input.url, branch: input.branch } as const;
      const refused = checkProject(asked);
      const workspace = input.sandbox === null ? undefined : find(input.sandbox);
      // A running sandbox is asked anew by the server; only a stopped one would be started for nothing.
      if (refused || !workspace || workspace.powerState === "On") return refused || null;
      const place = placeFor(
        { ...asked, sandbox: workspace.name },
        projects?.known[workspace.serverID] ?? [],
        projects?.pending.filter((p) => p.serverID === workspace.serverID && p.state !== "done") ?? [],
      );
      return "error" in place ? place.error : null;
    };

    // Creates the sandbox, or starts it, and hands the project to the server half.
    const submit = async (input: Input) => {
      let workspace: Workspace | undefined;
      const server = input.url === undefined ? null : serverOf(input.url);
      let accessChanged = false;
      const created = input.sandbox === null;
      try {
        if (created) {
          // Asked anew: a name may have been taken meanwhile.
          const [workspaces, disks] = await Promise.all([api.workspaces(), api.disks().catch(() => [])]);
          const name = sandboxName(projectName(input), [...workspaces, ...disks], data?.longest);
          // Its proxy has the server from the start.
          workspace = await api.create(newWorkspace(name, (input.options as SandboxOptions | undefined) ?? defaultOptions, server ? [server] : []));
          hideSandbox(workspace.serverID, false);
        } else {
          workspace = (await api.workspaces()).find((w) => w.serverID === input.sandbox);
          if (!workspace) return { error: "That sandbox is gone." };
          const change: Change = {};
          if (workspace.powerState !== "On") change.powerState = "On";
          // The user's click opens the typed server for this sandbox.
          if (server && !isOpen(workspace, server)) change.gitServers = [...(workspace.gitServers ?? []), server];
          if (Object.keys(change).length) {
            const changed = await api.patch(workspace.name, change);
            // Not where the host is reached anyway: nothing is replaced for it then.
            accessChanged = Boolean(change.gitServers && changed.gitServers?.includes(server!));
          }
        }
      } catch (error) {
        return { error: message(error) };
      }
      let reason: string;
      try {
        const added = await add({
          serverID: workspace.serverID,
          sandbox: workspace.name,
          kind: kind(input),
          name: input.name,
          ...(input.url === undefined ? {} : { url: input.url }),
          ...(input.branch ? { branch: input.branch } : {}),
          ...(accessChanged ? { accessChanged } : {}),
        });
        if (added.ok) {
          void queries.invalidateQueries({ queryKey: ["projects"] });
          openProjectPage(added.id, projectName(input));
          return null;
        }
        reason = added.error;
      } catch (error) {
        reason = message(error);
      }
      // The list has the sandbox before the sheet chooses it.
      await queries.invalidateQueries({ queryKey: ["new-project"] });
      return {
        error: created ? `The sandbox ${workspace.name} is there, but the project couldn't be added: ${reason}` : reason,
        sandbox: workspace.serverID,
      };
    };

    return {
      sandboxes: offered.map((w) => ({ id: w.serverID, label: w.name, stopped: w.powerState !== "On" })),
      opened: () => void refetch(),
      newName,
      NewOptions,
      note: (id, url) => {
        const workspace = id === null ? undefined : find(id);
        // Nothing is opened for what can't be created.
        const server = url && !refused.has(url) ? serverOf(url) : null;
        const opens = server && !isOpen(workspace ?? {}, server);
        const stopped = workspace?.powerState === "Off";
        if (opens) return stopped ? `It will be started, and its agents can connect to ${server}.` : `Its agents will be able to connect to ${server}.`;
        if (!workspace) return "";
        return (stopped ? "It is stopped and will be started. " : "") + sharedText(data?.costs ?? false);
      },
      look: async (url) => {
        const said = await look(url);
        if (said?.refused) refused.add(url);
        else refused.delete(url);
        return said;
      },
      check,
      submit,
    };
    // `offered` follows from the data.
  }, [data, projects, add, queries, refetch]);

  useEffect(() => provide(source), [provide, source]);
  return null;
}
