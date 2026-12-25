// Opens new projects once their sandboxes run. It hangs on no screen: the user may be anywhere,
// and Paseo mounts neither its sidebar nor our screens all the time.
import { ApiError } from "./api";
import { api } from "./data";
import { forgetNewProject, newProjects, onNewProjects, pruneProjects, watchProjects } from "./model";
import { openNewProject, place, store } from "./open";

declare const document: { visibilityState: string };

// It asks the server only while a project is waited for.
export function drive(): () => void {
  let timer: ReturnType<typeof setInterval> | undefined;
  let asking = false;
  let next = 0;

  const ask = async () => {
    asking = true;
    try {
      const workspaces = await api.workspaces();
      pruneProjects(store(), workspaces);
      for (const project of newProjects(store())) {
        const workspace = workspaces.find((w) => w.name === project.name && w.createdAt === project.createdAt);
        if (workspace?.phase !== "Running" || workspace.powerState !== "On") continue;
        // Without the repository the GitHub step comes next, so nothing is opened.
        if (workspace.repositoryMissing) forgetNewProject(store(), project.name);
        else void openNewProject(workspace);
      }
    } catch (error) {
      // Only a reload signs in again. Else the next look asks again.
      if (error instanceof ApiError && error.signedOut) next = Infinity;
    } finally {
      asking = false;
    }
  };

  // Often, to notice the user leaving.
  const look = () => {
    const now = Date.now();
    watchProjects(store(), place(), now);
    if (!newProjects(store()).length) {
      clearInterval(timer);
      timer = undefined;
    } else if (!asking && now >= next && document.visibilityState === "visible") {
      next = now + 5000;
      void ask();
    }
  };

  const wake = () => {
    if (timer !== undefined || !newProjects(store()).length) return;
    next = 0;
    timer = setInterval(look, 1000);
    look();
  };
  const unlisten = onNewProjects(wake);
  // Also after a reload while a project is being set up.
  wake();
  return () => {
    unlisten();
    clearInterval(timer);
  };
}
