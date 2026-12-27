// Ours: which projects each sandbox holds. A sandbox says so only while it is connected, so the
// names seen last are kept in the browser for the others.
import type { EnvironmentProject } from "@t3tools/client-runtime/state/models";

import { useEnvironments } from "../state/environments";
import { useProjects } from "../state/entities";

const KEY = "kaw-projects";

function kept(): Record<string, string[]> {
  try {
    return JSON.parse(localStorage.getItem(KEY) ?? "{}") as Record<string, string[]>;
  } catch {
    return {};
  }
}

// The folder for chats without a project is none.
export const projectsOf = (projects: ReadonlyArray<EnvironmentProject>, serverID: string) =>
  projects.filter((p) => p.environmentId === serverID && p.isScratch !== true);

// The names of a sandbox's projects, or undefined where they aren't known.
export function useSandboxProjects(): (serverID: string) => string[] | undefined {
  const projects = useProjects();
  const { environments } = useEnvironments();
  const seen = kept();
  const connected = environments.filter((e) => e.connection.phase === "connected").map((e) => e.environmentId as string);
  for (const id of connected) seen[id] = [...new Set(projectsOf(projects, id).map((p) => p.title))];
  if (connected.length) {
    try {
      localStorage.setItem(KEY, JSON.stringify(seen));
    } catch {
      // Only what a stopped sandbox held is lost.
    }
  }
  return (serverID) => seen[serverID];
}
