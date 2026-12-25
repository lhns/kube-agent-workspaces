// A sandbox from before has its own repository, which its last start may not have cloned.
// Signing in to GitHub copies it in; then it is added as a project.
import { useProjects } from "@getpaseo/plugin/client";
import { projectsAdd, repositoryName } from "../shared/projects";
import type { Workspace } from "./api";
import type { Theme } from "./controls";
import { useRefresh, useServer } from "./data";
import { missingRepository, onGitHub, repositoryPath } from "./model";
import { SignInDialog } from "./signin/dialog";
import { accounts } from "./signin/signin";

// Claude and Codex sign in at the composer (composer.tsx); GitHub isn't a model provider.
export const github = accounts.find((account) => account.id === "github")!;

export function useRepository(workspace: Workspace) {
  const path = repositoryPath(workspace);
  // Cloned since the last start shows in what Paseo knows about the folder.
  const found = useProjects({ hosts: [workspace.serverID], where: (p) => p.kind === "git" && p.rootPath === path }).length > 0;
  const missing = missingRepository(workspace, found);
  // Signing in to GitHub copies it in only from there.
  return { missing, wantsGitHub: missing && onGitHub(workspace.repository?.url ?? "") };
}

export function missingText(wantsGitHub: boolean): string {
  return wantsGitHub
    ? "The repository isn't in this sandbox yet. If it's private, sign in to GitHub to copy it in."
    : "The repository couldn't be copied into this sandbox at its last start.";
}

export function GitHubDialog({ theme, workspace, onDone, onClose }: { theme: Theme; workspace: Workspace; onDone?(complete: boolean): void; onClose(): void }) {
  const refresh = useRefresh();
  const add = useServer(projectsAdd);
  const path = repositoryPath(workspace);
  const added = useProjects({ hosts: [workspace.serverID], where: (p) => p.rootPath === path }).length > 0;
  const { missing } = useRepository(workspace);
  return (
    <SignInDialog
      theme={theme}
      serverId={workspace.serverID}
      name={workspace.name}
      account={github}
      costs={Boolean(workspace.cost)}
      onDone={(complete) => {
        onClose();
        onDone?.(complete);
        const url = workspace.repository?.url;
        const done = complete && missing && url && !added;
        void (done ? add({ serverID: workspace.serverID, sandbox: workspace.name, kind: "existing", name: repositoryName(url), url }) : Promise.resolve())
          .catch(() => {})
          .then(refresh);
      }}
      onClose={onClose}
    />
  );
}
