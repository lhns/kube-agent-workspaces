// Going from the screen to a workspace in Paseo, and to a terminal in it.
import { getPaseoClient, type PluginScreenProps } from "@getpaseo/plugin/client";
import type { Workspace } from "./api";
import { folder, signInScript, signInTitle, type Account } from "./model";

type Navigation = NonNullable<PluginScreenProps["navigation"]>;

// The repository's folder, if the clone is there.
async function openFolder(workspace: Workspace) {
  const client = getPaseoClient(workspace.serverID);
  const opened = await client.workspaces.open(folder(workspace)).catch(() => client.workspaces.open("/workspace"));
  // Paseo names it after the folder, which says nothing about which workspace it is. A name the
  // user gave stays.
  if (opened.name === opened.directory?.split("/").pop()) await opened.setTitle(workspace.name).catch(() => {});
  return opened;
}

export async function open(workspace: Workspace, navigation: Navigation): Promise<void> {
  const opened = await openFolder(workspace);
  navigation.openWorkspace({ serverId: workspace.serverID, workspaceId: opened.id });
}

// Runs the vendor's sign-in in a terminal of the workspace, or goes to the one still open.
export async function signIn(workspace: Workspace, account: Account, navigation: Navigation): Promise<void> {
  const opened = await openFolder(workspace);
  const title = signInTitle(account);
  const { entries } = await opened.terminals.list();
  const id =
    entries.find((terminal) => terminal.name === title)?.id ??
    (await opened.terminals.create({ name: title, command: "sh", args: ["-c", signInScript(account)] })).id;
  navigation.openWorkspace({ serverId: workspace.serverID, workspaceId: opened.id });
  await showTerminal(workspace.serverID, id);
}

// What Paseo's web app has on top of the plugin SDK's types, which leave the DOM out.
declare const window: {
  location: { pathname: string };
  history: { pushState(state: unknown, unused: string, url: string): void };
  dispatchEvent(event: unknown): void;
};
declare const PopStateEvent: new (type: string) => unknown;

// Brings the terminal's tab to the front. A plugin's workspace layout only reaches workspaces of
// the plugin's own host, the home server, so this asks the web app as its own URLs do:
// "?open=terminal:<id>" on the workspace's page.
async function showTerminal(serverID: string, terminalID: string): Promise<void> {
  const page = `/h/${encodeURIComponent(serverID)}/workspace/`;
  for (let tries = 0; tries < 50 && !window.location.pathname.startsWith(page); tries++) {
    await new Promise((done) => setTimeout(done, 100));
  }
  if (!window.location.pathname.startsWith(page)) return;
  window.history.pushState(null, "", `${window.location.pathname}?open=terminal:${encodeURIComponent(terminalID)}`);
  window.dispatchEvent(new PopStateEvent("popstate"));
}
