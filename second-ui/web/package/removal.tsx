// Ours: upstream's one dialog for removing a project offers to delete the sandboxes that are left
// without one (spec P3), ticked, as a deleted sandbox can be restored.
import { useState } from "react";

import { requestConfirmDialog } from "../confirmDialog";
import { stackedThreadToast, toastManager } from "../components/ui/toast";
import { readProjects } from "../state/entities";
import { api } from "./api";
import { projectsOf } from "./projects";
import type { Workspace } from "./rules/client/api";
import { keptFor } from "./rules/client/model";
import { deleteSandbox } from "./SandboxDialogs";
import { Check, problem, Text } from "./ui";

interface Removed {
  readonly environmentId: string;
  readonly id: string;
}

// The sandboxes this removal leaves without a project. Which sandbox is which comes from the
// platform's list, never from what a sandbox says. If it can't be read, they just stay.
async function emptied(members: ReadonlyArray<Removed>): Promise<Workspace[]> {
  const projects = readProjects();
  const gone = new Set(members.map((m) => `${m.environmentId} ${m.id}`));
  const ids = [...new Set(members.map((m) => m.environmentId))].filter((id) =>
    projectsOf(projects, id).every((p) => gone.has(`${p.environmentId} ${p.id}`)),
  );
  if (!ids.length) return [];
  const workspaces = await api.workspaces().catch(() => []);
  const found = await Promise.all(
    workspaces.filter((w) => ids.includes(w.serverID)).map(async (w) => ((await onItsWay(w)) ? [] : [w])),
  );
  return found.flat();
}

// A sandbox to which another project is on its way isn't offered for deletion.
async function onItsWay(workspace: Workspace) {
  if (!workspace.projects?.length) return false;
  const got = await api.projects(workspace.name).catch(() => undefined);
  return got?.projects.some((p) => p.state !== "done") ?? true;
}

function Going({ sandboxes, ticked, days }: { sandboxes: Workspace[]; ticked: Set<string>; days: number | undefined | null }) {
  // A state of its own: upstream's compiler wouldn't draw a changed set again.
  const [on, setOn] = useState<ReadonlySet<string>>(() => new Set(ticked));
  const one = sandboxes.length === 1;
  return (
    <div className="space-y-2" data-testid="kaw-going">
      {sandboxes.map((sandbox) => (
        <Check
          key={sandbox.name}
          label={one ? "Delete the sandbox too" : `Delete the sandbox ${sandbox.name} too`}
          // Removing is not carried over to Paseo (ADR 0043).
          hint={`${sandbox.name} has no other project here. Paseo may still list some.`}
          checked={on.has(sandbox.name)}
          onChange={(tick) => {
            if (tick) ticked.add(sandbox.name);
            else ticked.delete(sandbox.name);
            setOn(new Set(ticked));
          }}
        />
      ))}
      <Text>
        {days === null
          ? "A deleted sandbox can be restored on the Sandboxes page."
          : `Its files, chats and sign-ins are kept${keptFor(days)}, and you can restore it on the Sandboxes page.`}
      </Text>
    </div>
  );
}

// Asks in place of upstream's confirm. False: not confirmed. Otherwise what is left to do once the
// project is gone.
export async function confirmRemoval(message: string, members: ReadonlyArray<Removed>): Promise<false | (() => Promise<void>)> {
  const sandboxes = await emptied(members);
  const options = sandboxes.length ? await api.options().catch(() => undefined) : undefined;
  const ticked = new Set(sandboxes.map((s) => s.name));
  // Upstream's question, without its path and what it says of its own workings, with the name
  // users see, which apply.mjs puts in.
  const [question] = message.split("\n");
  // Never the browser's own box (R6): without the app's there is no question, and no removal.
  const confirmed = await requestConfirmDialog(`${question}\nIts threads are deleted from {APP}. The files stay.`, {
    variant: "destructive",
    confirmLabel: "Remove",
    ...(sandboxes.length
      ? { details: <Going sandboxes={sandboxes} ticked={ticked} days={options ? options.keptDiskDays : null} /> }
      : {}),
  });
  if (!confirmed) return false;
  return async () => {
    for (const sandbox of sandboxes.filter((s) => ticked.has(s.name))) {
      try {
        await deleteSandbox(sandbox);
      } catch (error) {
        toastManager.add(
          stackedThreadToast({ type: "error", title: `The sandbox ${sandbox.name} couldn't be deleted`, description: problem(error) }),
        );
      }
    }
  };
}
