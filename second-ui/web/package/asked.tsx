// Ours: the projects asked of the platform and not yet in a sandbox's list (P1), with how far
// they are (docs/research/projects-api.md): in the sidebar at once, and in New project.
import { useNavigate } from "@tanstack/react-router";
import { TriangleAlertIcon, XIcon } from "lucide-react";
import { useState } from "react";

import { Button } from "../components/ui/button";
import { Spinner } from "../components/ui/spinner";
import { stackedThreadToast, toastManager } from "../components/ui/toast";
import { readProjects } from "../state/entities";
import { api } from "./api";
import { RestartButton } from "./restart";
import type { GitAccount, Project, ProjectAccess, Projects, Workspace } from "./rules/client/api";
import { accountsOn, heldAccount, serverOf, withAccount } from "./rules/client/model";
import { useGitAccounts } from "./SandboxDialogs";
import { Choice, Text, useAction, useLoad } from "./ui";

export interface Asked {
  sandbox: Workspace;
  project: Project;
  answered: boolean;
  problem: Projects["problem"];
}

// Where the finished project is, in the app's own list of that sandbox.
export const madeProject = (sandbox: Workspace, path: string) =>
  readProjects().find((p) => p.environmentId === sandbox.serverID && p.workspaceRoot === path);

const forgotten = new Set<string>();

async function read(): Promise<Asked[]> {
  const sandboxes = (await api.workspaces()).filter((w) => w.projects?.length);
  const lists = await Promise.all(
    sandboxes.map(async (sandbox) => {
      // One sandbox's failure to answer is not the others'.
      const got = await api.projects(sandbox.name).catch(() => undefined);
      return (got?.projects ?? []).map((project) => ({ sandbox, project, answered: got!.answered, problem: got!.problem }));
    }),
  );
  return lists.flat().filter(({ sandbox, project }) => {
    // Done, and in the sandbox's list here: the request has served.
    if (project.state !== "done" || !madeProject(sandbox, project.path)) return !forgotten.has(project.id);
    if (!forgotten.has(project.id)) {
      forgotten.add(project.id);
      if (project.noBranch) {
        toastManager.add(
          stackedThreadToast({ type: "info", title: project.name, description: `The branch ${project.branch} wasn't there: it is on the repository's default one.` }),
        );
      }
      void api.forgetProject(sandbox.name, project.id).catch(() => forgotten.delete(project.id));
    }
    return false;
  });
}

export function useAsked() {
  // Often while something is on its way.
  return useLoad(read, (asked) => (asked?.some((a) => a.project.state !== "failed") ? 2500 : 8000));
}

function waitingText({ sandbox, project, answered, problem }: Asked) {
  if (problem === "restart") return `${sandbox.name} runs since before this feature. Stop and start it once.`;
  if (problem === "image") return `The image of ${sandbox.name} can't set up projects. Choose another sandbox, or ask the administrator.`;
  if (sandbox.waitsForRoom) return `Waiting for room to start ${sandbox.name}.`;
  if (sandbox.powerState === "Off") return `${sandbox.name} is stopped.`;
  if (!answered && sandbox.phase !== "Running") return `Waiting for ${sandbox.name} to start…`;
  return project.state === "working" || project.state === "done" ? "Setting up…" : "Waiting to be set up…";
}

function Failed({ sandbox, project, onDone }: { sandbox: Workspace; project: Project; onDone(): void }) {
  const { busy, error, run } = useAction();
  const navigate = useNavigate();
  const accounts = useGitAccounts();
  const failure = project.failure!;
  const host = project.url ? serverOf(project.url)?.toLowerCase() : null;
  const there: GitAccount[] = host ? accountsOn(accounts, host) : [];
  const [chosen, setChosen] = useState<string>();
  const account = there.find((a) => a.id === (chosen ?? heldAccount(accounts, sandbox, host ?? "")?.id ?? there[0]?.id));
  const signin = failure.code === "signin";
  const retry = (change: ProjectAccess & { kind?: "existing" }) => () =>
    void run(() => api.retryProject(sandbox.name, project.id, change)).then(onDone);
  return (
    <>
      <Text tone="danger">{failure.message}</Text>
      {/* From the sandbox: text, never markup. */}
      {failure.code === "other" && failure.text ? <Text>{failure.text}</Text> : null}
      {signin && there.length ? (
        <Choice
          label={`Account on ${host}`}
          value={account?.id ?? ""}
          options={there.map((a) => ({ value: a.id, label: a.login }))}
          onChange={setChosen}
        />
      ) : null}
      {error ? <Text tone="danger">{error}</Text> : null}
      <div className="flex flex-wrap gap-2">
        {signin && !there.length ? (
          <Button size="xs" type="button" onClick={() => void navigate({ to: "/settings/accounts" })}>
            Add Git account
          </Button>
        ) : null}
        {failure.code === "exists" ? (
          <Button size="xs" type="button" disabled={busy} onClick={retry({ kind: "existing" })}>
            Use that folder
          </Button>
        ) : null}
        {failure.code === "notfound" || failure.code === "exists" || (signin && !there.length) ? null : (
          <Button
            size="xs"
            type="button"
            disabled={busy}
            onClick={retry(signin && account ? { gitAccounts: withAccount(accounts, sandbox.gitAccounts ?? [], account) } : {})}
          >
            Try again
          </Button>
        )}
      </div>
    </>
  );
}

export function AskedRow({ onDone, ...asked }: Asked & { onDone(): void }) {
  const { sandbox, project, problem } = asked;
  const failed = project.state === "failed" && project.failure !== undefined;
  const { busy, error, run } = useAction();
  return (
    <li className="flex items-start gap-2 rounded-lg border p-2" data-asked={project.name}>
      <span className="mt-0.5 flex size-4 shrink-0 items-center justify-center">
        {failed || problem ? <TriangleAlertIcon className="size-4 text-destructive" /> : <Spinner className="size-3.5" />}
      </span>
      <div className="min-w-0 flex-1 space-y-1">
        <div className="wrap-anywhere text-sm">{project.name}</div>
        {failed ? <Failed sandbox={sandbox} project={project} onDone={onDone} /> : <Text>{waitingText(asked)}</Text>}
        {problem === "restart" ? <RestartButton name={sandbox.name} /> : null}
        {sandbox.powerState === "Off" && !failed ? (
          <Button size="xs" type="button" disabled={busy} onClick={() => void run(() => api.patch(sandbox.name, { powerState: "On" })).then(onDone)}>
            {`Start ${sandbox.name}`}
          </Button>
        ) : null}
        {error ? <Text tone="danger">{error}</Text> : null}
      </div>
      {project.state === "working" ? null : (
        <Button
          size="icon-xs"
          variant="ghost"
          type="button"
          aria-label={`Take ${project.name} off the list`}
          disabled={busy}
          onClick={() => void run(() => api.forgetProject(sandbox.name, project.id)).then(onDone)}
        >
          <XIcon />
        </Button>
      )}
    </li>
  );
}

// Above the sidebar's buttons.
export function PendingProjects() {
  const { data, reload } = useAsked();
  if (!data?.length) return null;
  return (
    <ul className="flex max-h-60 flex-col gap-2 overflow-y-auto px-2 pb-1" aria-label="Projects being set up">
      {data.map((asked) => (
        <AskedRow key={asked.project.id} {...asked} onDone={reload} />
      ))}
    </ul>
  );
}
