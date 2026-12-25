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
    kill: async () => {
      forget();
      await handle.kill().catch(() => {});
      await archive(serverId, workspaceId);
    },
  };
}

// Every terminal of the sandbox: a sign-in may have been started in another folder.
const terminals = async (serverId: string) => (await getPaseoClient(serverId).terminals.list()).entries;

const end = (serverId: string, ids: string[]) =>
  Promise.all(ids.map((id) => getPaseoClient(serverId).terminals.ref(id).kill().catch(() => {})));

// Its terminal's place belongs to no project and isn't shown in the sidebar, so it goes with it.
const archive = (serverId: string, workspaceId: string) =>
  getPaseoClient(serverId)
    .workspaces.ref(workspaceId)
    .archive({ force: true })
    .then(() => {}, () => {});

// The sign-in this browser started, if its terminal is still there; others of the account are then
// left over. Looking opens nothing.
export async function findSession(serverId: string, account: Account): Promise<Session | undefined> {
  const mine = started(store(), serverId, account);
  if (!mine) return;
  const { found, leftover } = signInTerminals(await terminals(serverId), account, mine);
  if (!found) {
    await archive(serverId, mine.workspaceId);
    remember(store(), serverId, account, undefined);
    return;
  }
  await end(serverId, leftover);
  return session(serverId, account, mine);
}

export async function startSession(serverId: string, account: Account): Promise<Session> {
  const client = getPaseoClient(serverId);
  await end(serverId, signInTerminals(await terminals(serverId), account, undefined).leftover);
  // The place of an earlier one that was left over.
  const before = started(store(), serverId, account);
  if (before) await archive(serverId, before.workspaceId);
  // Opening a folder instead would make a project of it. (The published types don't have this kind yet.)
  const workspace = await client.workspaces.create({ source: { kind: "managed_directory" }, background: true, title: "Sign-in" } as unknown as Parameters<
    typeof client.workspaces.create
  >[0]);
  const terminal = await workspace.terminals.create({ name: terminalName(account), command: "sh", args: ["-c", signInScript(account)], size });
  const mine = { workspaceId: workspace.id, id: terminal.id };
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
