// Ours: New project (spec P1, P2, A5), as Paseo's sheet does it (plugin/client/new-project.tsx):
// one request creates the sandbox and the project (docs/research/projects-api.md).
import { scopeProjectRef } from "@t3tools/client-runtime/environment";
import { useNavigate } from "@tanstack/react-router";
import { ChevronDownIcon } from "lucide-react";
import { useEffect, useState, useSyncExternalStore } from "react";

import { Button } from "../components/ui/button";
import { useNewThreadHandler } from "../hooks/useHandleNewThread";
import { readProjects, useProjects } from "../state/entities";
import { api } from "./api";
import { AskedRow, madeProject, useAsked } from "./asked";
import { Outdated } from "./restart";
import type { FoundRepository, GitAccount, GitCheck, NewProject, Project, SearchProblem, Workspace } from "./rules/client/api";
import {
  accountsOn,
  defaultOptions,
  destinationText,
  foundKey,
  heldAccount,
  httpsAddress,
  isDeleting,
  lookText,
  newWorkspace,
  presetAccount,
  sandboxName,
  searchQuery,
  serverOf,
  sshOnlyText,
  withAccount,
  type SandboxOptions,
} from "./rules/client/model";
import { checkProject, placeFor, repositoryName } from "./rules/shared/project-rules";
import { SandboxFields, useGitAccounts } from "./SandboxDialogs";
import { Choice, Field, Modal, problem as said, Said, Text, useAction, useLoad } from "./ui";

// Whether the dialog is open: it is asked for from many places and drawn once.
let open = false;
const listeners = new Set<() => void>();
const set = (value: boolean) => {
  open = value;
  for (const changed of listeners) changed();
};
const subscribe = (changed: () => void) => {
  listeners.add(changed);
  return () => void listeners.delete(changed);
};

export const openNewProject = () => set(true);

export function NewProjectHost() {
  const shown = useSyncExternalStore(subscribe, () => open);
  return shown ? <Dialog onClose={() => set(false)} /> : null;
}

async function lists() {
  const [me, workspaces, disks, options] = await Promise.all([
    api.me(),
    api.workspaces(),
    api.disks().catch(() => []),
    api.options().catch(() => undefined),
  ]);
  return { costs: Boolean(me.cost), workspaces, disks, options };
}

function Dialog({ onClose }: { onClose(): void }) {
  const [made, setMade] = useState<{ sandbox: Workspace; project: Project } | null>(null);
  return made ? <Progress {...made} onClose={onClose} /> : <Form onMade={(sandbox, project) => setMade({ sandbox, project })} onClose={onClose} />;
}

// How far the project is that was just asked for. Closing doesn't stop it.
function Progress({ sandbox, project, onClose }: { sandbox: Workspace; project: Project; onClose(): void }) {
  const { data, reload } = useAsked();
  const newThread = useNewThreadHandler();
  const navigate = useNavigate();
  // Subscribed, so that it is seen when it arrives.
  useProjects();
  const [seen, setSeen] = useState(false);
  const found = data?.find((a) => a.project.id === project.id);
  useEffect(() => {
    if (found) setSeen(true);
  }, [found]);
  const ready = madeProject(sandbox, project.path);
  // Taken off the list by someone, and not there.
  const gone = seen && !found && data !== undefined && !ready;
  return (
    <Modal
      title={ready && !found ? "Project ready" : "New project"}
      onClose={onClose}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>
            Close
          </Button>
          {ready && !found ? (
            <Button
              type="button"
              onClick={() => {
                onClose();
                const there = readProjects().find((p) => p.id === ready.id && p.environmentId === ready.environmentId);
                if (there) void newThread(scopeProjectRef(there.environmentId, there.id));
                else void navigate({ to: "/" });
              }}
            >
              Start a chat
            </Button>
          ) : null}
        </>
      }
    >
      {ready && !found ? (
        <Text tone="normal">{`${project.name} is in ${sandbox.name}.`}</Text>
      ) : gone ? (
        <Text tone="normal">{`${project.name} is no longer being set up.`}</Text>
      ) : (
        <>
          <ul>
            {found ? (
              <AskedRow {...found} onDone={reload} />
            ) : (
              <AskedRow sandbox={sandbox} project={project} answered={false} problem={undefined} onDone={reload} />
            )}
          </ul>
          <Text>It goes on when you close this, and shows at the bottom of the sidebar.</Text>
        </>
      )}
    </Modal>
  );
}

const NEW = "new";

function Form({ onMade, onClose }: { onMade(sandbox: Workspace, project: Project): void; onClose(): void }) {
  const { data, error: unreadable } = useLoad(lists);
  const accounts = useGitAccounts();
  const signIn = useLoad(api.accounts).data?.git;
  const navigate = useNavigate();
  const projects = useProjects();
  const { busy, error, run } = useAction();
  const [git, setGit] = useState(false);
  const [name, setName] = useState("");
  const [address, setAddress] = useState("");
  const [branch, setBranch] = useState("");
  const [chosenAccount, setChosenAccount] = useState<string>();
  const [sandbox, setSandbox] = useState(NEW);
  const [more, setMore] = useState(false);
  const [options, setOptions] = useState<SandboxOptions>(defaultOptions);
  const [picked, setPicked] = useState<FoundRepository>();

  // An SSH form of an address is used as its https one: sandboxes only connect over https.
  const ssh = git ? httpsAddress(address) : null;
  const url = git ? (ssh ?? address.trim()) : "";
  const host = serverOf(url);
  const usable = git && !checkProject({ kind: "clone", name: "", url });

  // Search, while what is typed is no address.
  const searchable = accounts.filter((a) => a.kind !== "git");
  const [search, setSearch] = useState<{ repositories: FoundRepository[]; problem?: SearchProblem }>();
  const query = git && searchable.length && !picked && !host && !ssh ? searchQuery(address) : null;
  useEffect(() => {
    if (query === null) return setSearch(undefined);
    let gone = false;
    const timer = setTimeout(() => {
      void api.searchRepositories(query).then(
        (got) => gone || setSearch({ repositories: got.repositories, ...(got.problems[0] ? { problem: got.problems[0] } : {}) }),
        (e) => gone || setSearch({ repositories: [], problem: { account: "", code: "", text: said(e) } }),
      );
    }, 400);
    return () => {
      gone = true;
      clearTimeout(timer);
    };
  }, [query]);

  // What the gateway sees at a typed address.
  const [look, setLook] = useState<{ url: string; answer?: GitCheck; refused?: string }>();
  useEffect(() => {
    if (!usable) return setLook(undefined);
    let gone = false;
    const timer = setTimeout(() => {
      void api.checkGit(url).then(
        (answer) => gone || setLook({ url, answer }),
        // An address the server refuses says why. Anything else: creating will tell.
        (e: unknown) => gone || setLook({ url, ...(e instanceof Error && "code" in e && e.code === "invalid" ? { refused: e.message } : {}) }),
      );
    }, 400);
    return () => {
      gone = true;
      clearTimeout(timer);
    };
  }, [url, usable]);
  const seen = look?.url === url ? look : undefined;
  const told =
    seen?.answer && ssh && seen.answer.state === "unreachable"
      ? { text: sshOnlyText(seen.answer.host), refused: false }
      : seen?.answer
        ? lookText(seen.answer)
        : seen?.refused
          ? { text: seen.refused, refused: true }
          : null;

  const there = host ? accountsOn(accounts, host) : [];
  const preset = host ? presetAccount(accounts, host, picked && foundKey(picked.cloneUrl) === foundKey(url) ? picked : undefined) : null;
  const account: GitAccount | undefined = there.find((a) => a.id === (chosenAccount ?? preset ?? ""));

  const offered = (data?.workspaces ?? []).filter((w) => w.phase !== "Error" && !isDeleting(localStorage, w));
  const workspace = offered.find((w) => w.name === sandbox);
  const projectName = name.trim() || (git ? repositoryName(url) : "");
  const taken = [...(data?.workspaces ?? []), ...(data?.disks ?? [])];
  const longest = data?.options?.maxNameLength;
  const says = destinationText(
    accounts,
    workspace,
    told?.refused ? null : host,
    account,
    !workspace && projectName && (!git || usable) ? sandboxName(projectName, taken, longest) : "",
    data?.costs ?? false,
  );

  const asked: NewProject = {
    kind: git ? "clone" : "folder",
    ...(name.trim() ? { name: name.trim() } : {}),
    ...(git ? { url, ...(branch.trim() ? { branch: branch.trim() } : {}) } : {}),
  };
  const submit = () =>
    run(async () => {
      const refused = checkProject({ kind: asked.kind, name, url, branch: git ? branch : "" });
      if (refused) throw new Said(refused);
      if (!workspace) {
        // Asked anew: a name may have been taken meanwhile.
        const [workspaces, disks] = await Promise.all([api.workspaces(), api.disks().catch(() => [])]);
        const sandbox = sandboxName(projectName, [...workspaces, ...disks], longest);
        const created = await api.create({ ...newWorkspace(sandbox, options, [], account ? [account.id] : []), project: asked });
        const [first] = created.projects ?? [];
        if (!first) throw new Said("The sandbox is there, but the project wasn't taken. Look on the Sandboxes page.");
        return onMade(created, { ...first, state: "waiting" });
      }
      // The server knows the projects asked for here, not those made in the sandbox: its list is looked at first.
      const place = placeFor(
        { sandbox: workspace.name, kind: asked.kind, name, url },
        projects.filter((p) => p.environmentId === workspace.serverID).map((p) => ({ name: p.title, path: p.workspaceRoot })),
        workspace.projects ?? [],
      );
      if ("error" in place) throw new Said(place.error);
      const held = host ? heldAccount(accounts, workspace, host) : undefined;
      const added = await api.addProject(workspace.name, {
        ...asked,
        ...(account && held?.id !== account.id ? { gitAccounts: withAccount(accounts, workspace.gitAccounts ?? [], account) } : {}),
        ...(workspace.powerState === "On" ? {} : { powerState: "On" }),
      });
      onMade({ ...workspace, powerState: "On" }, added);
    });

  const ready = git ? usable && !told?.refused : name.trim() !== "";
  return (
    <Modal
      title="New project"
      onClose={onClose}
      onSubmit={() => ready && void submit()}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onClose}>
            Cancel
          </Button>
          <Button type="submit" disabled={busy || !ready || !data}>
            {busy ? "Please wait…" : says.action}
          </Button>
        </>
      }
    >
      <Outdated />
      <div className="flex gap-2" role="tablist" aria-label="Kind">
        {[false, true].map((value) => (
          <Button key={String(value)} type="button" role="tab" size="sm" aria-selected={git === value} variant={git === value ? "default" : "outline"} onClick={() => setGit(value)}>
            {value ? "Git" : "Empty"}
          </Button>
        ))}
      </div>
      {git ? (
        <>
          <Field
            label="Repository"
            placeholder={searchable.length ? "Search your repositories or paste a Git URL" : "Paste a Git URL"}
            inputMode="url"
            autoFocus
            value={address}
            onChange={(e) => {
              setAddress(e.target.value);
              setPicked(undefined);
              setChosenAccount(undefined);
            }}
          />
          {ssh ? <Text data-testid="kaw-https">{`It is copied from ${ssh}.`}</Text> : null}
          {signIn && !accounts.length ? (
            <div className="space-y-1">
              <Text>Add a Git account to search your repositories, or paste an address.</Text>
              <Button type="button" size="xs" variant="outline" onClick={() => (onClose(), void navigate({ to: "/settings/accounts" }))}>
                Add Git account
              </Button>
            </div>
          ) : null}
          {search?.problem ? <Text tone="warning">{search.problem.text.charAt(0).toUpperCase() + search.problem.text.slice(1)}</Text> : null}
          {search?.repositories.length ? (
            <ul className="max-h-44 overflow-y-auto rounded-md border" aria-label="Your repositories">
              {search.repositories.map((r) => (
                <li key={r.id}>
                  <button
                    type="button"
                    className="block w-full px-3 py-2 text-start hover:bg-accent"
                    onClick={() => {
                      setPicked(r);
                      setAddress(r.cloneUrl);
                      setChosenAccount(undefined);
                    }}
                  >
                    <span className="wrap-anywhere block text-sm">{r.nameWithOwner}</span>
                    {r.description ? <span className="wrap-anywhere block text-muted-foreground text-xs">{r.description}</span> : null}
                  </button>
                </li>
              ))}
            </ul>
          ) : null}
          {told ? <Text tone={told.refused ? "danger" : "muted"} data-testid="kaw-look">{told.text}</Text> : null}
          {there.length ? (
            <Choice
              label="Git account"
              value={account?.id ?? "none"}
              options={[{ value: "none", label: "None" }, ...there.map((a) => ({ value: a.id, label: a.login }))]}
              onChange={setChosenAccount}
            />
          ) : null}
          <Field label="Branch" placeholder="The repository's default" value={branch} onChange={(e) => setBranch(e.target.value)} />
          <Field label="Name" placeholder={usable ? repositoryName(url) : ""} value={name} onChange={(e) => setName(e.target.value)} />
        </>
      ) : (
        <Field label="Name" autoFocus value={name} onChange={(e) => setName(e.target.value)} />
      )}
      {says.note ? <Text tone="normal" data-testid="kaw-destination">{says.note}</Text> : null}
      <Button type="button" variant="ghost" size="sm" aria-expanded={more} onClick={() => setMore(!more)}>
        <ChevronDownIcon className={more ? "rotate-180" : ""} />
        More options
      </Button>
      {more ? (
        <>
          <Choice
            label="Sandbox"
            value={sandbox}
            options={[{ value: NEW, label: "Its own sandbox" }, ...offered.map((w) => ({ value: w.name, label: w.powerState === "On" ? w.name : `${w.name} (stopped)` }))]}
            onChange={setSandbox}
          />
          {!workspace && data?.options ? <SandboxFields options={data.options} value={options} onChange={setOptions} /> : null}
        </>
      ) : null}
      {unreadable ? <Text tone="danger">{said(unreadable)}</Text> : null}
      {error ? <Text tone="danger" data-testid="kaw-dialog-error">{error}</Text> : null}
    </Modal>
  );
}
