// Ours: the Sandboxes page (spec S1 to S5), and the ways to it.
import { useNavigate } from "@tanstack/react-router";
import { BoxIcon } from "lucide-react";
import { useEffect, useState } from "react";

import { SettingsPageContainer, SettingsSection } from "../components/settings/settingsLayout";
import { Badge } from "../components/ui/badge";
import { Button } from "../components/ui/button";
import { SidebarMenuButton, SidebarMenuItem } from "../components/ui/sidebar";
import { answering, api } from "./api";
import { useSandboxProjects } from "./projects";
import { isOutdated, OUTDATED, RestartButton, useAnswering, useRestarting } from "./restart";
import type { Disk, Workspace } from "./rules/client/api";
import {
  costText,
  deletionSoon,
  deletionText,
  diskKey,
  isDeleting,
  pollInterval,
  pruneDeleting,
  repositoryText,
  shownMessage,
  sizeText,
  stateText,
} from "./rules/client/model";
import {
  AccessDialog,
  DeleteDialog,
  DeleteKeptDialog,
  DiskDialog,
  NewSandboxDialog,
  RestoreDialog,
  StopDialog,
} from "./SandboxDialogs";
import type { Setup } from "./rules/client/api";
import { showScript } from "./Setup";
import { SetupOnCard, useCardSetup } from "./setupOn";
import { problem, Text, useAction, useLoad } from "./ui";

type What = "access" | "disk" | "stop" | "delete";
type Asked = { what: What; workspace: Workspace } | { what: "new" } | { what: "restore" | "kept"; disk: Disk } | null;

const missingText =
  "The repository isn't in this sandbox yet. If it's private, choose an account under Access and restart the sandbox.";

async function overview() {
  const [me, workspaces, disks] = await Promise.all([api.me(), api.workspaces(), api.disks()]);
  return { me, workspaces, disks };
}

export function SandboxesPage() {
  // Disks asked to be deleted: they stay listed until they are gone.
  const [deleting, setDeleting] = useState<ReadonlySet<string>>(new Set());
  const page = useLoad(overview, (data) =>
    // Often: the interface in a sandbox answers a moment after it says it runs.
    pollInterval(data?.workspaces, data?.disks.some((d) => deleting.has(diskKey(d))) || data?.workspaces.some((w) => isDeleting(localStorage, w))) < 30000 ||
    data?.workspaces.some((w) => w.phase === "Running" && !answering.has(w.serverID))
      ? 3000
      : 15000,
  );
  const options = useLoad(api.options);
  const projects = useSandboxProjects();
  // None with a gateway from before it: then there is no switch.
  const setup = useCardSetup();
  const [asked, setAsked] = useState<Asked>(null);
  const listed = page.data?.workspaces;
  useEffect(() => {
    if (listed) pruneDeleting(localStorage, listed);
  }, [listed]);
  const closing = { onClose: () => setAsked(null), onDone: page.reload };

  if (!page.data) {
    return (
      <SettingsPageContainer>
        {page.error ? (
          <div className="flex flex-col items-start gap-3">
            <Text tone="danger" data-testid="kaw-error">{problem(page.error)}</Text>
            <Button size="sm" variant="outline" onClick={page.reload}>
              Try again
            </Button>
          </div>
        ) : (
          <Text>Loading…</Text>
        )}
      </SettingsPageContainer>
    );
  }

  const { me, workspaces, disks } = page.data;
  // A restored disk can stay listed for a moment. A sandbox with a problem hasn't taken it.
  const kept = disks.filter((disk) => !workspaces.some((w) => w.name === disk.name && w.phase !== "Error"));
  const newButton = (
    <Button size="sm" onClick={() => setAsked({ what: "new" })}>
      New sandbox
    </Button>
  );
  return (
    <SettingsPageContainer>
      {page.error ? <Text tone="danger" data-testid="kaw-error">{problem(page.error)}</Text> : null}
      {workspaces.length === 0 ? (
        <div className="flex flex-col items-center gap-3 py-10 text-center">
          <h2 className="font-semibold text-base">No sandbox yet</h2>
          <Text tone="normal">Agents work in their own safe machine.</Text>
          {newButton}
        </div>
      ) : (
        <SettingsSection
          title="Your sandboxes"
          headerAction={newButton}
          description="A sandbox is an isolated machine. Its projects share its files, access, disk, Git accounts and cost limit."
          variant="plain"
        >
        <div className="space-y-3 px-3 sm:px-4">
            {me.cost ? <Text tone="normal" data-testid="kaw-month">{`Model costs this month: ${costText(me.cost)}`}</Text> : null}
            <ul className="flex flex-col gap-3">
              {workspaces.map((workspace) => (
                <Card
                  key={workspace.name}
                  workspace={workspace}
                  projects={projects(workspace.serverID)}
                  setup={setup}
                  canAccess={options.data !== undefined}
                  onDone={page.reload}
                  ask={(what) => setAsked({ what, workspace })}
                />
              ))}
            </ul>
        </div>
        </SettingsSection>
      )}
      {kept.length ? (
        <SettingsSection title="Deleted sandboxes" description="Their files are kept, so that you can restore them." variant="plain">
        <div className="space-y-3 px-3 sm:px-4">
            <ul className="flex flex-col gap-3">
              {kept.map((disk) => (
                <li key={diskKey(disk)} className="flex flex-wrap items-center justify-between gap-2 rounded-xl border p-4" data-kept={disk.name}>
                  <div className="min-w-0 flex-1 basis-52 space-y-1">
                    <div className="wrap-anywhere font-medium text-sm">{disk.name}</div>
                    <Text>{[disk.repository ? repositoryText(disk.repository) : "", sizeText(disk.storage)].filter(Boolean).join(" · ")}</Text>
                    {disk.deletesAt && !deleting.has(diskKey(disk)) ? (
                      <Text tone={deletionSoon(disk.deletesAt) ? "warning" : "muted"}>{deletionText(disk.deletesAt)}</Text>
                    ) : null}
                  </div>
                  {deleting.has(diskKey(disk)) ? (
                    <Text>Deleting…</Text>
                  ) : (
                    <div className="flex gap-2">
                      <Button size="sm" variant="outline" onClick={() => setAsked({ what: "restore", disk })}>
                        Restore
                      </Button>
                      <Button size="sm" variant="destructive-outline" onClick={() => setAsked({ what: "kept", disk })}>
                        Delete
                      </Button>
                    </div>
                  )}
                </li>
              ))}
            </ul>
        </div>
        </SettingsSection>
      ) : null}
      {asked?.what === "new" ? <NewSandboxDialog options={options.data} workspaces={workspaces} disks={kept} {...closing} /> : null}
      {asked?.what === "restore" ? <RestoreDialog disk={asked.disk} options={options.data} {...closing} /> : null}
      {asked?.what === "kept" ? (
        <DeleteKeptDialog disk={asked.disk} onDeleted={() => setDeleting((keys) => new Set(keys).add(diskKey(asked.disk)))} {...closing} />
      ) : null}
      {asked?.what === "access" && options.data ? <AccessDialog workspace={asked.workspace} options={options.data} {...closing} /> : null}
      {asked?.what === "disk" ? <DiskDialog workspace={asked.workspace} {...closing} /> : null}
      {asked?.what === "stop" ? <StopDialog workspace={asked.workspace} {...closing} /> : null}
      {asked?.what === "delete" ? (
        <DeleteDialog workspace={asked.workspace} options={options.data} projects={projects(asked.workspace.serverID)} {...closing} />
      ) : null}
    </SettingsPageContainer>
  );
}

function Card({ workspace, projects, setup, canAccess, onDone, ask }: {
  workspace: Workspace;
  projects: string[] | undefined;
  setup: Setup | undefined;
  canAccess: boolean;
  onDone(): void;
  ask(what: What): void;
}) {
  const { busy, error, run } = useAction();
  const navigate = useNavigate();
  const { name, phase, cost, serverID, powerState } = workspace;
  const restarting = useRestarting(name);
  const answers = useAnswering(serverID);
  const outdated = isOutdated(workspace) || Boolean(restarting);
  // Still listed for a while after it was deleted.
  if (isDeleting(localStorage, workspace)) {
    return (
      <li className="flex flex-wrap justify-between gap-2 rounded-xl border p-4" data-sandbox={name}>
        <span className="wrap-anywhere font-medium text-sm">{name}</span>
        <Text>Deleting…</Text>
      </li>
    );
  }
  const waiting = phase === "Running" && powerState === "On" && !answers;
  const said = outdated
    ? OUTDATED
    : (answers ? "" : shownMessage(workspace.message ?? "")) ||
    (waiting ? "Waiting for the interface in the sandbox." : "");
  const variant = workspace.waitsForRoom ? "warning" : phase === "Error" ? "error" : phase === "Running" ? "success" : "secondary";
  return (
    <li className="space-y-2 rounded-xl border p-4" data-sandbox={name}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="wrap-anywhere min-w-0 font-semibold text-sm">{name}</h3>
        <Badge variant={variant} size="sm" data-testid="kaw-state">
          {stateText(workspace)}
        </Badge>
      </div>
      {said ? <Text tone={phase === "Error" ? "danger" : "muted"} data-testid="kaw-message">{said}</Text> : null}
      <Text tone="normal" data-testid="kaw-projects">
        {projects === undefined
          ? "Its projects show while it runs."
          : projects.length
            ? `Projects: ${projects.join(", ")}`
            : "No projects yet."}
      </Text>
      <Text>{[cost ? `Model costs: ${costText(cost)}` : "", `Disk: ${sizeText(workspace.storage)}`].filter(Boolean).join(" · ")}</Text>
      {workspace.repositoryMissing && phase === "Running" ? <Text tone="normal">{missingText}</Text> : null}
      {error ? <Text tone="danger">{error}</Text> : null}
      {workspace.projects?.some((p) => !projects?.includes(p.name)) ? (
        <Text tone="normal">{`Being set up: ${workspace.projects
          .filter((p) => !projects?.includes(p.name))
          .map((p) => p.name)
          .join(", ")}`}</Text>
      ) : null}
      {setup && workspace.useSetup !== undefined ? (
        <SetupOnCard
          workspace={workspace}
          setup={setup}
          onDone={onDone}
          onDisk={() => ask("disk")}
          onScript={() => {
            showScript();
            void navigate({ to: "/settings/setup" });
          }}
        />
      ) : null}
      <div className="flex flex-wrap gap-2 pt-1">
        {outdated ? <RestartButton name={name} /> : null}
        {restarting ? null : powerState === "On" ? (
          <Button size="sm" variant="outline" onClick={() => ask("stop")}>
            Stop
          </Button>
        ) : (
          <Button
            size="sm"
            disabled={busy}
            onClick={() => void run(() => api.patch(name, { powerState: "On" })).then(onDone)}
          >
            Start
          </Button>
        )}
        <Button size="sm" variant="outline" disabled={!canAccess} onClick={() => ask("access")}>
          Access
        </Button>
        <Button size="sm" variant="outline" onClick={() => ask("disk")}>
          Add disk space
        </Button>
        <Button size="sm" variant="destructive-outline" onClick={() => ask("delete")}>
          Delete
        </Button>
      </div>
    </li>
  );
}

export const SandboxesItem = () => {
  const navigate = useNavigate();
  return (
    <SidebarMenuItem className="min-w-0 *:max-w-full">
      <SidebarMenuButton aria-label="Sandboxes" title="Sandboxes" size="icon" onClick={() => void navigate({ to: "/settings/sandboxes" })}>
        <BoxIcon />
      </SidebarMenuButton>
    </SidebarMenuItem>
  );
};

export const SandboxesButton = ({ variant = "default" }: { variant?: "default" | "outline" }) => {
  const navigate = useNavigate();
  return (
    <Button size="sm" variant={variant} onClick={() => void navigate({ to: "/settings/sandboxes" })}>
      Show sandboxes
    </Button>
  );
};
