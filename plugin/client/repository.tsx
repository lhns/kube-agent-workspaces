// A sandbox from before has its own repository, which its last start may not have cloned.
import { useProjects } from "@getpaseo/plugin/client";
import type { Workspace } from "./api";
import { missingRepository, repositoryPath } from "./model";

export function useMissingRepository(workspace: Workspace): boolean {
  const path = repositoryPath(workspace);
  // Cloned since the last start shows in what Paseo knows about the folder.
  const found = useProjects({ hosts: [workspace.serverID], where: (p) => p.kind === "git" && p.rootPath === path }).length > 0;
  return missingRepository(workspace, found);
}

export const missingText =
  "The repository isn't in this sandbox yet. If it's private, choose an account under Access and restart the sandbox.";
