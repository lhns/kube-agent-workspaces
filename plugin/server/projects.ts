// Adds projects to sandboxes, waiting for those that aren't running yet (ADR 0034). It lives on
// the home server, so it goes on when every browser is closed, and two tabs can't do it twice.
import { randomUUID } from "node:crypto";
import { mkdir, readFile, rename, writeFile } from "node:fs/promises";
import { dirname } from "node:path";
import {
  checkProject,
  placeFor,
  stored,
  type Added,
  type Known,
  type Pending,
  type Stored,
} from "../shared/projects.ts";
import { failure } from "./failure.ts";

// What is used of the connection the plugin's handlers get. The methods that add projects are our
// Paseo's (patches/paseo/0014), which the published types don't know.
export interface Paseo {
  hosts: {
    list(): Promise<{ hosts: { serverId: string | null; status: string }[] }>;
    client(serverId: string): Promise<{ projects: Projects; dispose(): Promise<void> }>;
  };
  projects: object;
}

export interface Project {
  projectId: string;
  projectDisplayName: string;
  projectCustomName?: string | null;
  projectRootPath: string;
  projectKind: Known["kind"];
}

interface Result {
  project: Project | null;
  error: string | null;
  errorCode?: string | null;
}

export interface Projects {
  list(): Promise<{ projects: Project[] }>;
  createDirectory?(input: { parentPath: string; name: string }): Promise<Result>;
  clone?(input: { repo: string; targetDirectory: string }): Promise<Result>;
  add?(cwd: string): Promise<Result>;
  switchBranch?(cwd: string, branch: string): Promise<{ success: boolean }>;
  rename?(projectId: string, customName: string): Promise<unknown>;
}

const PARENT = "/workspace";
const MINUTE = 60_000;
// How long a change of what a sandbox may reach gets to arrive.
const SETTLING = 2 * MINUTE;

const message = (error: unknown) => (error instanceof Error ? error.message : String(error));
const shown = (p: Project) => p.projectCustomName ?? p.projectDisplayName;

function within<T>(ms: number, promise: Promise<T>): Promise<T> {
  let timer: ReturnType<typeof setTimeout>;
  const late = new Promise<never>((_, reject) => (timer = setTimeout(() => reject(new Error("timed out")), ms)));
  return Promise.race([promise, late]).finally(() => clearTimeout(timer));
}

// What goes: projects done a while ago, and whatever belongs to a sandbox that is gone. One just
// created may take a moment to be listed.
export function prune({ pending, known }: Stored, listed: Set<string>, now: number): Stored {
  return {
    version: 1,
    pending: pending
      .map((p) => (!p.listed && listed.has(p.serverID) ? { ...p, listed: true } : p))
      .filter((p) => !(p.state === "done" && now - (p.doneAt ?? 0) > 10 * MINUTE))
      .filter((p) => listed.has(p.serverID) || (!p.listed && now - p.createdAt <= 15 * MINUTE)),
    known: Object.fromEntries(Object.entries(known).filter(([id]) => listed.has(id))),
  };
}

// `pause`: between two tries while a sandbox's new proxy isn't there yet.
export function createProjects({ file, now = Date.now, every = 2000, pause = 5000 }: { file: string; now?: () => number; every?: number; pause?: number }) {
  let data: Stored = { version: 1, pending: [], known: {} };
  // Lent by whoever calls; there is none after a restart until a browser asks.
  let paseo: Paseo | undefined;
  let timer: ReturnType<typeof setInterval> | undefined;
  // One sandbox, one job.
  const jobs = new Map<string, Promise<void>>();
  const looks = new Map<string, Promise<void>>();
  const lookedAt = new Map<string, number>();

  const loaded = readFile(file, "utf8")
    .then((text) => {
      data = stored.parse(JSON.parse(text));
      // Whoever worked on them is gone.
      for (const p of data.pending) if (p.state === "working") p.state = "waiting";
    })
    // Missing or broken: nothing is kept.
    .catch(() => {});

  let writes = Promise.resolve();
  function save(): Promise<void> {
    writes = writes
      .then(async () => {
        await mkdir(dirname(file), { recursive: true });
        await writeFile(`${file}.new`, JSON.stringify(data));
        await rename(`${file}.new`, file);
      })
      .catch((error) => console.error("kaw: the projects weren't saved", error));
    return writes;
  }

  // Nothing happens to an entry that was taken off the list meanwhile.
  function set(id: string, change: Partial<Pending>): Promise<void> {
    const entry = data.pending.find((p) => p.id === id);
    if (entry) Object.assign(entry, change);
    return save();
  }

  // The sandboxes by server ID, and whether each is online. Also drops what went with one.
  async function hosts(): Promise<Map<string, boolean>> {
    const list = (await paseo!.hosts.list()).hosts;
    const found = new Map(list.flatMap((h) => (h.serverId ? [[h.serverId, h.status === "online"] as const] : [])));
    const kept = prune(data, new Set(found.keys()), now());
    if (JSON.stringify(kept) !== JSON.stringify(data)) {
      data = kept;
      await save();
    }
    return found;
  }

  const online = async (serverID: string) => Boolean((await hosts().catch(() => undefined))?.get(serverID));

  async function remember(serverID: string, projects: Projects): Promise<void> {
    const list = (await projects.list()).projects;
    data.known[serverID] = list.map((p) => ({ id: p.projectId, name: shown(p), path: p.projectRootPath, kind: p.projectKind }));
    lookedAt.set(serverID, now());
    await save();
  }

  // A sandbox that doesn't answer keeps its old list.
  function look(serverID: string): Promise<void> {
    let running = looks.get(serverID);
    if (!running) {
      running = (async () => {
        const connecting = paseo!.hosts.client(serverID);
        try {
          await within(5000, connecting.then((sandbox) => remember(serverID, sandbox.projects)));
        } finally {
          connecting.then((sandbox) => sandbox.dispose()).catch(() => {});
        }
      })()
        .catch((error) => console.warn("kaw: a sandbox didn't list its projects", message(error)))
        .finally(() => looks.delete(serverID));
      looks.set(serverID, running);
    }
    return running;
  }

  async function work(entry: Pending): Promise<void> {
    const { id, serverID, kind, name, folder, url, branch } = entry;
    // Not there after all: the next round tries again.
    const sandbox = await paseo!.hosts.client(serverID).catch(() => undefined);
    if (!sandbox) return;
    const { projects } = sandbox;
    const path = `${PARENT}/${folder}`;
    const there = async () => (await projects.list()).projects.find((p) => p.projectRootPath === path);
    // A sandbox that went away hasn't refused anything.
    const fail = async (text: string, errorCode?: string | null) =>
      set(id, (await online(serverID)) ? { state: "failed", failure: failure(text, url, errorCode) } : { state: "waiting" });
    try {
      await set(id, { state: "working" });
      let project = await there();
      // Somebody else's: not to be renamed, and not what was asked for.
      if (project && !entry.started && kind !== "existing") return await fail("", "directory_exists");
      // The home server has no way to see that the new proxy is there, so after a change of access
      // it tries until it is.
      const since = entry.firstTry ?? now();
      if (entry.accessChanged) await set(id, { firstTry: since });
      while (!project) {
        await set(id, { started: true });
        let result: Result;
        try {
          result =
            kind === "folder"
              ? await projects.createDirectory!({ parentPath: PARENT, name: folder })
              : kind === "clone"
                ? await projects.clone!({ repo: url!, targetDirectory: PARENT })
                : await projects.add!(path);
        } catch (error) {
          result = { project: null, error: message(error) };
        }
        // The answer can get lost while the clone finishes.
        project = result.project ?? (await there().catch(() => undefined));
        if (project) break;
        const why = failure(result.error ?? "", url, result.errorCode);
        if (!entry.accessChanged || why.code === "exists" || now() - since >= SETTLING) return await fail(result.error ?? "", result.errorCode);
        await new Promise((resolve) => setTimeout(resolve, pause));
        // Taken off the list, or the sandbox is gone or stopped: the next round sees to it.
        if (stopped || !data.pending.some((p) => p.id === id)) return;
        if (!(await online(serverID))) return await set(id, { state: "waiting" });
      }
      // Also for a project found there: the restart may have come before the branch.
      let noBranch = false;
      if (branch) {
        const switched = await projects.switchBranch!(project.projectRootPath, branch).catch(() => ({ success: false }));
        noBranch = !switched.success;
        if (noBranch && !(await online(serverID))) return await set(id, { state: "waiting" });
      }
      // The project is there either way.
      if (shown(project) !== name) {
        await projects.rename!(project.projectId, name).catch((error) => console.warn("kaw: a project kept its folder's name", message(error)));
      }
      await set(id, { state: "done", projectId: project.projectId, noBranch, doneAt: now() });
      await remember(serverID, projects).catch(() => {});
    } catch (error) {
      await fail(message(error));
    } finally {
      await sandbox.dispose().catch(() => {});
    }
  }

  // One round: starts what can be started, and resolves once that is through.
  async function run(): Promise<void> {
    await loaded;
    if (!paseo) return;
    const found = await hosts();
    const started: Promise<void>[] = [];
    for (const entry of data.pending) {
      if (entry.state !== "waiting" || !found.get(entry.serverID) || jobs.has(entry.serverID)) continue;
      const job = work(entry).finally(() => {
        jobs.delete(entry.serverID);
        // It may wait again, and the timer stopped while nothing did.
        start();
      });
      jobs.set(entry.serverID, job);
      started.push(job);
    }
    await Promise.all(started);
  }

  let stopped = false;

  function idle(): void {
    clearInterval(timer);
    timer = undefined;
  }

  function stop(): void {
    stopped = true;
    idle();
  }

  // Runs while something waits.
  function start(): void {
    if (stopped || timer || !every || !data.pending.some((p) => p.state === "waiting")) return;
    const round = () => {
      if (!data.pending.some((p) => p.state === "waiting")) return idle();
      run().catch((error) => console.warn("kaw: projects wait", message(error)));
    };
    timer = setInterval(round, every);
    round();
  }

  async function lend(lent: Paseo): Promise<void> {
    paseo = lent;
    await loaded;
  }

  return {
    run,
    stop,

    async state(lent: Paseo, fresh = false): Promise<Pick<Stored, "pending" | "known">> {
      await lend(lent);
      const found = await hosts().catch(() => undefined);
      const due = [...(found ?? [])].filter(([id, on]) => on && (fresh || now() - (lookedAt.get(id) ?? -Infinity) > 20_000));
      await Promise.all(due.map(([id]) => look(id)));
      start();
      return { pending: data.pending, known: data.known };
    },

    async add(lent: Paseo, input: Added): Promise<{ ok: true; id: string } | { ok: false; error: string }> {
      await lend(lent);
      if (!("createDirectory" in lent.projects)) return { ok: false, error: "This Paseo can't add projects from here." };
      const refused = checkProject(input);
      if (refused) return { ok: false, error: refused };
      const { serverID, sandbox, kind } = input;
      const url = input.url?.trim() || undefined;
      const branch = (kind === "clone" && input.branch?.trim()) || undefined;
      if ((await hosts().catch(() => undefined))?.get(serverID)) await look(serverID);

      // Nothing waits from here on, so that two calls can't both find a name free.
      const known = data.known[serverID] ?? [];
      // Those that are done are among the known, unless their project was removed again.
      const pending = data.pending.filter((p) => p.serverID === serverID && p.state !== "done");
      const place = placeFor(input, known, pending);
      if ("error" in place) return { ok: false, error: place.error };
      const { name, folder } = place;

      const id = randomUUID();
      data.pending.push({
        id, serverID, sandbox, kind, name, folder, url: kind === "folder" ? undefined : url, branch,
        accessChanged: input.accessChanged || undefined, createdAt: now(), listed: false, state: "waiting",
      });
      await save();
      start();
      return { ok: true, id };
    },

    async retry(lent: Paseo, id: string, kind?: Pending["kind"], accessChanged?: boolean): Promise<void> {
      await lend(lent);
      const entry = data.pending.find((p) => p.id === id);
      if (entry?.state === "failed") {
        await set(id, { state: "waiting", failure: undefined, firstTry: undefined, accessChanged, ...(kind ? { kind } : {}) });
      }
      start();
    },

    async forget(lent: Paseo, id: string): Promise<void> {
      await lend(lent);
      data.pending = data.pending.filter((p) => p.id !== id);
      await save();
    },
  };
}
