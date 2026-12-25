// Going from our screens to a workspace in Paseo.
import { getPaseoClient, type PluginPaseoApi, type PluginScreenProps } from "@getpaseo/plugin/client";
import type { Workspace } from "./api";
import { folder, forgetNewProject, hideHost, newProjects, placeOf, waitsAt, type Store } from "./model";

type Navigation = NonNullable<PluginScreenProps["navigation"]>;

// What Paseo's web app has on top of the plugin SDK's types, which leave the DOM out.
declare const window: { location: { pathname: string; search: string }; dispatchEvent(event: object): void };
declare const Event: new (type: string) => object;
declare const localStorage: Store | undefined;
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

// Why a project couldn't be opened by itself, by its sandbox's name.
export const failures = new Map<string, string>();

export async function open(workspace: Workspace, navigation: Navigation): Promise<void> {
  const opened = await openFolder(workspace);
  failures.delete(workspace.name);
  forgetNewProject(store(), workspace.name);
  navigation.openWorkspace({ serverId: workspace.serverID, workspaceId: opened.id });
}

// Which of our screens is in front, in any of the copies Paseo keeps of them.
export const place = () => placeOf(window.location.pathname, window.location.search);
export const onScreen = () => place() !== null;

// Only our screens get to go anywhere; what opens a project by itself borrows theirs.
let navigation: Navigation | undefined;
export function lendNavigation(lent: Navigation | undefined): void {
  if (lent) navigation = lent;
}

// Takes a sandbox's project out of the sidebar, or lets it back.
export function hideSandbox(serverID: string, hide: boolean): void {
  hideHost(typeof localStorage === "undefined" ? undefined : localStorage, serverID, hide, Date.now());
  window.dispatchEvent(new Event("kaw-hidden-hosts"));
}

// Lent by the plugin when it starts.
let projects: PluginPaseoApi["projects"] | undefined;
export function lendProjects(lent: PluginPaseoApi["projects"]): void {
  projects = lent;
}

// Lent like it: only the plugin itself can open its page in Paseo's settings.
let settings: ((id: string) => void) | undefined;
export function lendSettings(lent: (id: string) => void): void {
  settings = lent;
}
export const openAccounts = () => settings?.("accounts");

// Paseo's "New workspace" page with the project chosen, where its first task is typed. False while
// Paseo doesn't know the project yet.
function compose(hostId: string, id: string | null): boolean {
  if (!id) return false;
  try {
    // Paseo reads only the host and the project from a reference.
    projects?.ref({ kind: "project", key: `${hostId}/${id}`, hostId, id }).open();
    return Boolean(projects);
  } catch {
    return false;
  }
}

// A dialog the user is in is not to be pulled away from under them.
let dialogs = 0;
export function holdOpening(): () => void {
  dialogs++;
  return () => void dialogs--;
}

const pause = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));
const opening = new Set<string>();

// Opens a new sandbox's project, once: in front of the user if they still wait for it, on the page
// for its first task, else only into the sidebar. A host that just came online may not answer at once.
export async function openNewProject(workspace: Workspace): Promise<void> {
  const { name, serverID } = workspace;
  const entry = () => newProjects(store()).find((p) => p.name === name);
  if (opening.has(name) || !entry()) return;
  try {
    // Throws until Paseo is connected to the sandbox; the next look tries again.
    getPaseoClient(serverID);
  } catch {
    return;
  }
  opening.add(name);
  try {
    for (let attempt = 1; entry(); attempt++) {
      try {
        // A sandbox restored from before may not have the folder, only /workspace: the last try takes it.
        const opened = await openFolder(workspace, attempt >= 10);
        // Paseo learns of the project a moment after it opened.
        for (let look = 1; ; look++) {
          while (dialogs > 0) await pause(500);
          const project = entry();
          if (!project) return;
          if (!waitsAt(place(), project, Date.now()) || compose(serverID, opened.projectId)) break;
          if (look >= 10) {
            // The workspace itself, rather than leaving the user waiting.
            navigation?.openWorkspace({ serverId: serverID, workspaceId: opened.id });
            break;
          }
          await pause(500);
        }
        forgetNewProject(store(), name);
        return;
      } catch (error) {
        if (attempt >= 10) {
          // Said before it is forgotten, which tells the screens.
          failures.set(name, error instanceof Error ? error.message : String(error));
          forgetNewProject(store(), name);
          return;
        }
        await pause(3000);
      }
    }
  } finally {
    opening.delete(name);
  }
}
