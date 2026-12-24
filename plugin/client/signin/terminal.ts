// The terminal a sign-in runs in, on the sandbox's Paseo.
import { getPaseoClient } from "@getpaseo/plugin/client";
import { remember, signInScript, signInTerminals, size, started, terminalName, type Account, type Started, type Store } from "./signin";

export interface Session extends Started {
  lines(): Promise<string[] | undefined>; // undefined: the terminal is gone
  write(text: string): Promise<void>;
  // Forgets it, so that it isn't taken up again.
  forget(): void;
  kill(): Promise<void>;
}

declare const sessionStorage: Store | undefined;
const store = () => (typeof sessionStorage === "undefined" ? undefined : sessionStorage);

function session(serverId: string, account: Account, { workspaceId, id }: Started): Session {
  const handle = getPaseoClient(serverId).terminals.ref(id);
  const forget = () => {
    if (started(store(), serverId, account)?.id === id) remember(store(), serverId, account, undefined);
  };
  return {
    workspaceId,
    id,
    async lines() {
      const { lines, totalLines } = await handle.capture();
      return totalLines === 0 ? undefined : lines;
    },
    write: async (text) => void (await handle.write(text)),
    forget,
    // Already gone is as good as ended.
    kill: () => {
      forget();
      return handle.kill().catch(() => {});
    },
  };
}

// Every terminal of the sandbox: a sign-in may have been started in another folder.
const terminals = async (serverId: string) => (await getPaseoClient(serverId).terminals.list()).entries;

const end = (serverId: string, ids: string[]) =>
  Promise.all(ids.map((id) => getPaseoClient(serverId).terminals.ref(id).kill().catch(() => {})));

// The sign-in this browser started, if its terminal is still there; others of the account are then
// left over. Looking opens nothing.
export async function findSession(serverId: string, account: Account): Promise<Session | undefined> {
  const mine = started(store(), serverId, account);
  if (!mine) return;
  const { found, leftover } = signInTerminals(await terminals(serverId), account, mine);
  if (!found) {
    remember(store(), serverId, account, undefined);
    return;
  }
  await end(serverId, leftover);
  return session(serverId, account, mine);
}

export async function startSession(serverId: string, directory: string, name: string, account: Account): Promise<Session> {
  const client = getPaseoClient(serverId);
  await end(serverId, signInTerminals(await terminals(serverId), account, undefined).leftover);
  // A sandbox from before may not have the folder, only /workspace.
  const opened = await client.workspaces.open(directory).catch(() => client.workspaces.open("/workspace"));
  // Paseo names it after the folder; a name the user gave stays.
  if (opened.name === opened.directory?.split("/").pop()) await opened.setTitle(name).catch(() => {});
  const terminal = await opened.terminals.create({ name: terminalName(account), command: "sh", args: ["-c", signInScript(account)], size });
  const mine = { workspaceId: opened.id, id: terminal.id };
  remember(store(), serverId, account, mine);
  return session(serverId, account, mine);
}

declare const window: { location: { assign(url: string): void } };

// The fallback: the terminal itself, by loading the workspace's page. Asking the running app
// doesn't do: a workspace it has shown before doesn't get a tab for a new terminal. It is not
// taken up again: the page reflows it to the browser's width, which can cut a link.
export function showTerminal(serverId: string, { workspaceId, id, forget }: Session): void {
  forget();
  const page = `/h/${encodeURIComponent(serverId)}/workspace/${encodeURIComponent(workspaceId)}`;
  window.location.assign(`${page}?open=terminal:${encodeURIComponent(id)}`);
}
