// The terminal a sign-in runs in, on the sandbox's Paseo.
import { getPaseoClient } from "@getpaseo/plugin/client";
import { signInScript, size, terminalName, type Account } from "./signin";

export interface Session {
  workspaceId: string;
  id: string;
  lines(): Promise<string[] | undefined>; // undefined: the terminal is gone
  write(text: string): void;
  kill(): Promise<void>;
}

function session(serverId: string, workspaceId: string, id: string): Session {
  const handle = getPaseoClient(serverId).terminals.ref(id);
  return {
    workspaceId,
    id,
    async lines() {
      const { lines, totalLines } = await handle.capture();
      return totalLines === 0 ? undefined : lines;
    },
    write: (text) => void handle.write(text),
    // Already gone is as good as ended.
    kill: () => handle.kill().catch(() => {}),
  };
}

// The sign-in still running from before, if any. Looking opens nothing.
export async function findSession(serverId: string, directory: string, account: Account): Promise<Session | undefined> {
  const { entries } = await getPaseoClient(serverId).terminals.list({ cwd: directory });
  const found = entries.find((terminal) => terminal.name === terminalName(account));
  return found && session(serverId, found.workspaceId, found.id);
}

export async function startSession(serverId: string, directory: string, name: string, account: Account): Promise<Session> {
  const client = getPaseoClient(serverId);
  // A sandbox from before may not have the folder, only /workspace.
  const opened = await client.workspaces.open(directory).catch(() => client.workspaces.open("/workspace"));
  // Paseo names it after the folder; a name the user gave stays.
  if (opened.name === opened.directory?.split("/").pop()) await opened.setTitle(name).catch(() => {});
  const terminal = await opened.terminals.create({ name: terminalName(account), command: "sh", args: ["-c", signInScript(account)], size });
  return session(serverId, opened.id, terminal.id);
}

declare const window: { location: { assign(url: string): void } };

// The fallback: the terminal itself, by loading the workspace's page. Asking the running app
// doesn't do: a workspace it has shown before doesn't get a tab for a new terminal.
export function showTerminal(serverId: string, { workspaceId, id }: Session): void {
  const page = `/h/${encodeURIComponent(serverId)}/workspace/${encodeURIComponent(workspaceId)}`;
  window.location.assign(`${page}?open=terminal:${encodeURIComponent(id)}`);
}
