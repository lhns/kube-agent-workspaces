// Going from the screen to a workspace in Paseo.
import { getPaseoClient, type PluginScreenProps } from "@getpaseo/plugin/client";
import type { Workspace } from "./api";
import { folder, forgetNewProject, newProjects, stayed, watchProjects, type Store } from "./model";

type Navigation = NonNullable<PluginScreenProps["navigation"]>;

// What Paseo's web app has on top of the plugin SDK's types, which leave the DOM out.
declare const window: { location: { pathname: string } };
declare const sessionStorage: Store | undefined;

// Per tab, and kept over a reload.
export const store = () => (typeof sessionStorage === "undefined" ? undefined : sessionStorage);

// The repository's folder, or the one of the sandbox's name. A sandbox from before may have
// neither, only /workspace; one just created has its folder, so there a failure is first taken as one.
async function openFolder(workspace: Workspace, fallback = true) {
  const client = getPaseoClient(workspace.serverID);
  const opened = await client.workspaces.open(folder(workspace)).catch((error) => {
    if (!fallback) throw error;
    return client.workspaces.open("/workspace");
  });
  // Paseo names it after the folder, which says nothing about which workspace it is. A name the
  // user gave stays.
  if (opened.name === opened.directory?.split("/").pop()) await opened.setTitle(workspace.name).catch(() => {});
  return opened;
}

export async function open(workspace: Workspace, navigation: Navigation): Promise<void> {
  const opened = await openFolder(workspace);
  forgetNewProject(store(), workspace.name);
  navigation.openWorkspace({ serverId: workspace.serverID, workspaceId: opened.id });
}

// The plugin's screen, in any of the copies Paseo keeps of it.
export const onScreen = () => window.location.pathname.includes("/plugin/kube-agent-workspaces/");

// Looks whether the user leaves while a project is being set up. Not tied to a copy of the
// screen, which may be gone by then.
let watching: ReturnType<typeof setInterval> | undefined;
export function watchNewProjects(): void {
  const look = () => {
    watchProjects(store(), onScreen(), Date.now());
    if (!newProjects(store()).length) {
      clearInterval(watching);
      watching = undefined;
    }
  };
  if (watching !== undefined) return;
  watching = setInterval(look, 1000);
  look();
}

// A dialog the user is in is not to be pulled away from under them.
let dialogs = 0;
export function holdOpening(): () => void {
  dialogs++;
  return () => void dialogs--;
}

const pause = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));
const opening = new Set<string>();

// Opens a new sandbox's project, once: in front of the user if they still wait on the screen,
// else only into the sidebar. A host that just came online may not answer at once.
export async function openNewProject(workspace: Workspace, navigation: Navigation): Promise<void> {
  const { name, serverID } = workspace;
  const entry = () => newProjects(store()).find((p) => p.name === name);
  if (opening.has(name) || !entry()) return;
  opening.add(name);
  try {
    for (let attempt = 1; entry(); attempt++) {
      try {
        // A sandbox restored from before may not have the folder, only /workspace: the last try takes it.
        const opened = await openFolder(workspace, attempt >= 10);
        while (dialogs > 0) await pause(500);
        const project = entry();
        if (!project) return;
        forgetNewProject(store(), name);
        if (onScreen() && stayed(project, Date.now())) navigation.openWorkspace({ serverId: serverID, workspaceId: opened.id });
        return;
      } catch (error) {
        if (attempt >= 10) {
          forgetNewProject(store(), name);
          throw error;
        }
        await pause(3000);
      }
    }
  } finally {
    opening.delete(name);
  }
}
