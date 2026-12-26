// What our Paseo (patches/paseo/0015) mounts once, apart from any screen: it says where new
// projects go, which makes Paseo's "Add project" sheet ours, lends it the search over the user's
// Git accounts, and asks about a sandbox whose last project was removed.
import { type PluginHostProps } from "@getpaseo/plugin/client";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useState, type ComponentType } from "react";
import { checkProject, placeFor, projectsAdd, projectsState, repositoryName } from "../shared/projects";
import { useAccounts, useRefreshAccounts } from "./account/data";
import { AddGitAccountDialog, NewTokenDialog } from "./account/git";
import { AccountSignIn } from "./account/sign-in";
import { ApiError, type Change, type GitAccount, type Workspace } from "./api";
import { message, type Theme } from "./controls";
import { api, useOptions, useProjectsState, useServer } from "./data";
import { LastProjectDialog, SandboxFields } from "./dialogs";
import { accountName, accountsOn, defaultOptions, forgeOf, foundKey, heldAccount, httpsAddress, isDeleting, isOpen, lookText, newWorkspace, opensText, presetAccount, sandboxChange, sandboxName, searchQuery, serverOf, sharedText, sshOnlyText, withAccount, type SandboxOptions } from "./model";
import { hideSandbox, lendOpen, openProjectPage, store } from "./open";

// The types of our Paseo's plugin SDK, which the published one doesn't have yet.
interface Input {
  sandbox: string | null;
  name: string;
  url?: string;
  branch?: string;
  options?: unknown;
  // The Git account chosen for the repository.
  account?: string;
}

// A button beside a text of the sheet's.
interface Action {
  label: string;
  run(): void;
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
  search: {
    // Changes when another search would find something else.
    key: string;
    placeholder: string;
    // Instead of a list, where there is nothing to search.
    hint: { text: string; action?: Action } | null;
    run(query: string): Promise<{ repositories: Choice[]; problem: { text: string; action?: Action } | null }>;
  };
  accounts(url: string): { options: { id: string; label: string; forge?: string }[]; preset: string | null };
  // The https address of an SSH form, which is used in its place.
  https(typed: string): string | null;
  // `ssh`: the address was typed in such a form.
  look(url: string, ssh?: boolean): Promise<{ text: string; refused: boolean; login?: boolean; action?: Action } | null>;
  // What is said of where the project goes, and what the button is called.
  says(input: Input, project: string): { note: string; action: string };
  check(input: Input): string | null;
  submit(input: Input): Promise<{ error: string; sandbox?: string } | null>;
}

// As Paseo's search answers.
interface Choice {
  id: string;
  nameWithOwner: string;
  cloneUrl: string;
  cloneProtocol: "https";
  forge?: string;
  description: string | null;
  updatedAt: string | null;
}

// The dialog the sheet asked for, which is drawn here.
type Asked = { what: "add"; host?: string } | { what: "renew"; account: GitAccount } | null;

export interface NewProjectProps extends PluginHostProps {
  open(sandbox?: string): void;
  provide(source: Source | null): void;
}

export function NewProject({ theme, layout, open, provide }: NewProjectProps) {
  lendOpen(open);
  // The API is on the origin of the web app; the desktop and phone apps have none.
  if (layout.platform !== "web") return null;
  return (
    <>
      <Provide theme={theme} provide={provide} />
      <LastProject theme={theme} />
    </>
  );
}

// What the sheet was told about a typed address, and what the accounts found, by address: its
// account field and lines follow from them.
const looked = new Map<string, { refused: boolean }>();
const found = new Map<string, { account: string; visibility: string; canPush: boolean }>();

function NewOptions({ theme, value, onChange }: OptionsProps) {
  const options = useOptions();
  if (!options.data) return null;
  return <SandboxFields theme={theme} options={options.data} value={(value as SandboxOptions | undefined) ?? defaultOptions} onChange={onChange} />;
}

function Provide({ theme, provide }: { theme: Theme; provide: NewProjectProps["provide"] }) {
  const [asked, setAsked] = useState<Asked>(null);
  const git = useAccounts().data?.git;
  const refreshAccounts = useRefreshAccounts();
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

    const accounts = git?.accounts ?? [];
    const searchable = accounts.filter((a) => a.kind !== "git");
    const addAccount = (host?: string): Action => ({ label: "Add Git account", run: () => setAsked({ what: "add", ...(host ? { host } : {}) }) });
    // The one chosen for the repository; only on its own server.
    const chosenFor = (input: Input) => accountsOn(accounts, serverOf(input.url ?? "") ?? "").find((a) => a.id === input.account);

    const search: Source["search"] = {
      key: accounts.map((a) => `${a.id} ${a.signInNeeded}`).join(),
      placeholder: searchable.length ? "Search your repositories or paste a Git URL" : "Paste a Git URL or owner/repo",
      hint: searchable.length
        ? null
        : git && !accounts.length
          ? { text: "Add a Git account to search your repositories, or paste an address.", action: addAccount() }
          : { text: "Paste a Git URL or owner/repo" },
      run: async (query) => {
        const { repositories, problems } = await api.searchRepositories(searchQuery(query));
        const problem = problems[0];
        const failed = accounts.find((a) => a.id === problem?.account);
        const renew: Action | undefined =
          failed && problem?.code === "conflict"
            ? { label: failed.pasted || !git?.signIn ? "New token" : "Sign in again", run: () => setAsked({ what: "renew", account: failed }) }
            : undefined;
        return {
          repositories: repositories.map((r) => {
            found.set(foundKey(r.cloneUrl), r);
            const owner = accounts.find((a) => a.id === r.account);
            const by = accounts.length > 1 ? owner : undefined;
            const forge = owner && forgeOf(owner);
            return {
              ...(forge ? { forge } : {}),
              id: r.id,
              nameWithOwner: r.nameWithOwner,
              cloneUrl: r.cloneUrl,
              cloneProtocol: "https" as const,
              description: [by && accountName(by).replace(" on ", " · "), r.description].filter(Boolean).join(" · ") || null,
              updatedAt: r.updatedAt || null,
            };
          }),
          problem: problem ? { text: problem.text.charAt(0).toUpperCase() + problem.text.slice(1), ...(renew ? { action: renew } : {}) } : null,
        };
      },
    };

    const look: Source["look"] = async (url, ssh) => {
      // Not half an address.
      if (checkProject({ kind: "clone", name: "", url })) return null;
      try {
        const answer = await api.checkGit(url.trim());
        // Which address is used is said where nothing else is.
        const said =
          ssh && answer.state === "unreachable"
            ? { text: sshOnlyText(answer.host), refused: false }
            : (lookText(answer) ?? (ssh ? { text: `It is copied from ${url}.`, refused: false } : null));
        looked.set(url, { refused: Boolean(said?.refused) });
        const none = answer.state === "login" && git && !accountsOn(accounts, serverOf(url) ?? "").length;
        return said && { ...said, ...(answer.state === "login" ? { login: true } : {}), ...(none ? { action: addAccount(answer.host) } : {}) };
      } catch (error) {
        // An address the server refuses says why. Anything else: creating will tell.
        const refused = error instanceof ApiError && error.code === "invalid";
        looked.set(url, { refused });
        return refused ? { text: (error as ApiError).message, refused } : null;
      }
    };

    const says: Source["says"] = (input, project) => {
      const account = chosenFor(input);
      const workspace = input.sandbox === null ? undefined : find(input.sandbox);
      // Nothing changes for what can't be created.
      const host = input.url && !looked.get(input.url)?.refused ? serverOf(input.url) : null;
      if (!workspace) {
        const uses = account ? `, which can use ${accountName(account)}` : "";
        const opens = host && !account && !isOpen({}, host) ? opensText(host) : "";
        return { note: [`It gets its own sandbox, called ${newName(project)}${uses}.`, opens].filter(Boolean).join(" "), action: "Create project" };
      }
      const change = sandboxChange(accounts, workspace, host, account);
      const stopped = workspace.powerState === "Off" ? "It is stopped and will be started." : "";
      // Where a server is opened that says it all.
      const rest = change.opens ? [change.note] : [change.note, stopped, sharedText(data?.costs ?? false)];
      return { note: [`It goes into the sandbox ${workspace.name}.`, ...rest].filter(Boolean).join(" "), action: change.action };
    };

    // Creates the sandbox, or starts it, and hands the project to the server half.
    const submit = async (input: Input) => {
      let workspace: Workspace | undefined;
      const server = input.url === undefined ? null : serverOf(input.url);
      const account = chosenFor(input);
      let accessChanged = false;
      const created = input.sandbox === null;
      try {
        if (created) {
          // Asked anew: a name may have been taken meanwhile.
          const [workspaces, disks] = await Promise.all([api.workspaces(), api.disks().catch(() => [])]);
          const name = sandboxName(projectName(input), [...workspaces, ...disks], data?.longest);
          // Its proxy has the server, or the account that opens it, from the start.
          workspace = await api.create(
            newWorkspace(name, (input.options as SandboxOptions | undefined) ?? defaultOptions, server && !account ? [server] : [], account ? [account.id] : []),
          );
          hideSandbox(workspace.serverID, false);
        } else {
          workspace = (await api.workspaces()).find((w) => w.serverID === input.sandbox);
          if (!workspace) return { error: "That sandbox is gone." };
          const change: Change = {};
          if (workspace.powerState !== "On") change.powerState = "On";
          // The user's click gives the sandbox the account, or opens the typed server for it.
          const held = server ? heldAccount(accounts, workspace, server) : undefined;
          if (account && held?.id !== account.id) change.gitAccounts = withAccount(accounts, workspace.gitAccounts ?? [], account);
          else if (server && !account && !held && !isOpen(workspace, server)) change.gitServers = [...(workspace.gitServers ?? []), server];
          if (Object.keys(change).length) {
            const changed = await api.patch(workspace.name, change);
            // Not where the host is reached anyway: nothing is replaced for it then.
            accessChanged = Boolean(change.gitAccounts || (change.gitServers && changed.gitServers?.includes(server!)));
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
      opened: () => {
        void refetch();
        // An account may have been added elsewhere meanwhile.
        void refreshAccounts();
      },
      newName,
      NewOptions,
      search,
      accounts: (url) => {
        const host = serverOf(url) ?? "";
        return {
          options: accountsOn(accounts, host).map((a) => {
            const forge = forgeOf(a);
            return { id: a.id, label: a.login, ...(forge ? { forge } : {}) };
          }),
          preset: presetAccount(accounts, host, found.get(foundKey(url))),
        };
      },
      https: httpsAddress,
      look,
      says,
      check,
      submit,
    };
    // `offered` follows from the data.
  }, [data, git, projects, add, queries, refetch]);

  useEffect(() => provide(source), [provide, source]);
  // The search runs again with what the dialog changed; what was typed stays.
  const close = () => {
    setAsked(null);
    void refreshAccounts();
  };
  if (asked?.what === "add") return <AddGitAccountDialog theme={theme} signIn={Boolean(git?.signIn)} at="new-project" host={asked.host} onClose={close} />;
  if (asked?.what === "renew") {
    const { account } = asked;
    return account.pasted || !git?.signIn ? (
      <NewTokenDialog theme={theme} account={account} onClose={close} />
    ) : (
      <AccountSignIn theme={theme} pending={{ at: "new-project", provider: "github", label: account.login, account: account.id }} onClose={close} />
    );
  }
  return null;
}

declare const window: {
  addEventListener(type: string, listener: (event: { detail: { serverIDs: string[]; project: string } }) => void): void;
  removeEventListener(type: string, listener: (event: never) => void): void;
};

// Our Paseo says so (patches/paseo/0009) when a removal left a sandbox without a project.
function LastProject({ theme }: { theme: Theme }) {
  const state = useServer(projectsState);
  const [asked, setAsked] = useState<{ workspace: Workspace; project: string }[]>([]);
  useEffect(() => {
    const listener = ({ detail }: { detail: { serverIDs: string[]; project: string } }) =>
      void Promise.all([api.workspaces(), state({})]).then(([workspaces, { pending }]) => {
        const emptied = workspaces.filter(
          (w) =>
            detail.serverIDs.includes(w.serverID) &&
            // Not while another project is on its way there.
            !pending.some((p) => p.serverID === w.serverID && p.state !== "done"),
        );
        setAsked((list) => [...list, ...emptied.map((workspace) => ({ workspace, project: detail.project }))]);
        // Without an answer the sandbox just stays.
      }, () => {});
    window.addEventListener("kaw-last-project", listener);
    return () => window.removeEventListener("kaw-last-project", listener);
  }, [state]);
  const first = asked[0];
  return first ? (
    <LastProjectDialog
      key={first.workspace.name}
      theme={theme}
      workspace={first.workspace}
      project={first.project}
      onClose={() => setAsked((list) => list.slice(1))}
    />
  ) : null;
}
