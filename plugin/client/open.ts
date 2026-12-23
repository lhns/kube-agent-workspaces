// Going from the screen to a workspace in Paseo, and to a terminal in it.
import { getPaseoClient, type PluginScreenProps } from "@getpaseo/plugin/client";
import type { Workspace } from "./api";
import { folder, signInScript, signInTitle, type Account } from "./model";

type Navigation = NonNullable<PluginScreenProps["navigation"]>;

async function openAs(workspace: Workspace, directory: string) {
  const opened = await getPaseoClient(workspace.serverID).workspaces.open(directory);
  // Paseo names it after the folder, which says nothing about which workspace it is. A name the
  // user gave stays.
  if (opened.name === opened.directory?.split("/").pop()) await opened.setTitle(workspace.name).catch(() => {});
  return opened;
}

// The repository's folder, if the clone is there.
function openFolder(workspace: Workspace) {
  return openAs(workspace, folder(workspace)).catch(() => openAs(workspace, "/workspace"));
}

// Whether the repository's folder is there: Paseo refuses to open one that isn't.
export function cloned(workspace: Workspace): Promise<boolean> {
  return openAs(workspace, folder(workspace)).then(
    () => true,
    () => false,
  );
}

export async function open(workspace: Workspace, navigation: Navigation): Promise<void> {
  const opened = await openFolder(workspace);
  navigation.openWorkspace({ serverId: workspace.serverID, workspaceId: opened.id });
}

// What Paseo's web app has on top of the plugin SDK's types, which leave the DOM out.
declare const window: { location: { assign(url: string): void } };

// Runs the vendor's sign-in in a terminal of the workspace, or goes to the one still open.
export async function signIn(workspace: Workspace, account: Account): Promise<void> {
  const opened = await openFolder(workspace);
  const title = signInTitle(account);
  const { entries } = await opened.terminals.list();
  const id =
    entries.find((terminal) => terminal.name === title)?.id ??
    (await opened.terminals.create({ name: title, command: "sh", args: ["-c", signInScript(account)] })).id;
  // By loading the workspace's page, as a link to the terminal would. Asking the running app
  // doesn't do: a workspace it has shown before doesn't get a tab for a new terminal, and a
  // plugin's workspace layout only reaches workspaces of the home server.
  const page = `/h/${encodeURIComponent(workspace.serverID)}/workspace/${encodeURIComponent(opened.id)}`;
  window.location.assign(`${page}?open=terminal:${encodeURIComponent(id)}`);
}
