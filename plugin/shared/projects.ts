// The projects being set up and those each sandbox held when last looked at (ADR 0034): what the
// plugin's server half keeps, and the calls the app makes to it.
import { defineRpc } from "@getpaseo/plugin";
import { z } from "zod";

// "private" is from before Git accounts, in what the server half kept.
export const failureCode = z.enum(["signin", "private", "blocked", "unreachable", "notfound", "exists", "timeout", "other"]);
export type FailureCode = z.infer<typeof failureCode>;

const kind = z.enum(["folder", "clone", "existing"]);

export const pendingProject = z.object({
  id: z.string(),
  serverID: z.string(),
  // The sandbox's name, for texts.
  sandbox: z.string(),
  kind,
  // What the project is called, and its folder below /workspace.
  name: z.string(),
  folder: z.string(),
  url: z.string().optional(),
  branch: z.string().optional(),
  createdAt: z.number(),
  // Whether the home server has listed the sandbox since.
  listed: z.boolean(),
  state: z.enum(["waiting", "working", "failed", "done"]),
  // Whether it was asked for in the sandbox: what is there then is this one.
  started: z.boolean().optional(),
  // What the sandbox may reach was changed for it: its new proxy may not be there yet.
  accessChanged: z.boolean().optional(),
  firstTry: z.number().optional(),
  failure: z.object({ code: failureCode, text: z.string() }).optional(),
  projectId: z.string().optional(),
  // Done, but the branch wasn't there.
  noBranch: z.boolean().optional(),
  doneAt: z.number().optional(),
});
export type Pending = z.infer<typeof pendingProject>;

export const knownProject = z.object({
  id: z.string(),
  name: z.string(),
  path: z.string(),
  kind: z.enum(["git", "non_git", "directory"]),
});
export type Known = z.infer<typeof knownProject>;

export const stored = z.object({
  version: z.literal(1),
  pending: z.array(pendingProject),
  // By server ID.
  known: z.record(z.string(), z.array(knownProject)),
});
export type Stored = z.infer<typeof stored>;

const added = z.object({
  serverID: z.string().min(1),
  sandbox: z.string(),
  kind,
  // Left empty with a repository: the repository's name.
  name: z.string(),
  url: z.string().optional(),
  branch: z.string().optional(),
  accessChanged: z.boolean().optional(),
});
export type Added = z.infer<typeof added>;

export const projectsState = defineRpc({
  name: "projects.state",
  input: z.object({ fresh: z.boolean().optional() }),
  output: stored.pick({ pending: true, known: true }),
});
export const projectsAdd = defineRpc({
  name: "projects.add",
  input: added,
  output: z.union([z.object({ ok: z.literal(true), id: z.string() }), z.object({ ok: z.literal(false), error: z.string() })]),
});
export const projectsRetry = defineRpc({
  name: "projects.retry",
  // "existing" takes the folder that is there.
  input: z.object({ id: z.string(), kind: kind.optional(), accessChanged: z.boolean().optional() }),
  output: z.object({}),
});
export const projectsForget = defineRpc({ name: "projects.forget", input: z.object({ id: z.string() }), output: z.object({}) });

// The folder a repository is cloned into, as Paseo names it.
export function repositoryName(url: string): string {
  const path = url.trim().replace(/\/+$/, "");
  return path.slice(path.lastIndexOf("/") + 1).replace(/\.git$/, "");
}

// A name as a folder or a sandbox can have it; "" if nothing is left of it.
export function slug(name: string, longest = 25): string {
  return name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^[^a-z]+/, "")
    .slice(0, longest)
    .replace(/-+$/, "");
}

export function freeName(wanted: string, taken: (name: string) => boolean): string {
  let name = wanted;
  for (let n = 2; taken(name); n++) name = `${wanted}-${n}`;
  return name;
}

// Why these can't be added, as the dialog says it, or "".
export function checkProject({ kind, name, url = "", branch = "" }: Pick<Added, "kind" | "name" | "url" | "branch">): string {
  // No "@" before the path: a token in an address would be kept and logged.
  const address = /^https:\/\/[^\s/?#@]+\/[^\s?#]*[^\s?#/][^\s?#]*$/i;
  // The folder is named after its end, which mustn't lead out of /workspace.
  if ((kind === "clone" || url.trim()) && (!address.test(url.trim()) || /^\.{0,2}$/.test(repositoryName(url)))) {
    return "Use the address you clone from, starting with https://";
  }
  if (/^-|\s/.test(branch.trim())) return "This isn't a branch name.";
  const given = name.trim();
  if (!given && kind !== "clone") return "Give the project a name.";
  if (given.length > 100) return "Use a name of at most 100 characters.";
  // Without a repository the folder is named after it.
  if (kind === "existing" && !url && /[/\\]|^\./.test(given)) return "Use a name without / or \\ that doesn't start with a dot.";
  return "";
}

// What the project is called and its folder below /workspace, or why that sandbox can't take it.
// The server decides; the dialog asks first, so that no sandbox is started for nothing.
export function placeFor(
  { sandbox, kind, name, url = "" }: Pick<Added, "sandbox" | "kind" | "name" | "url">,
  known: readonly Known[],
  // Those of this sandbox that are not done: the done ones are among the known.
  pending: readonly Pick<Pending, "name" | "folder">[],
): { name: string; folder: string } | { error: string } {
  const address = url.trim();
  const called = name.trim() || repositoryName(address);
  const takenFolder = (f: string) => known.some((k) => k.path === `/workspace/${f}`) || pending.some((p) => p.folder === f);
  const already = (n: string) => `${sandbox} already has a project named ${n}. `;
  if (known.some((k) => k.name === called) || pending.some((p) => p.name === called)) {
    return { error: already(called) + (kind === "clone" ? "Choose another sandbox." : "Choose another name or another sandbox.") };
  }
  const folder = kind === "folder" ? freeName(slug(called) || "project", takenFolder) : address ? repositoryName(address) : called;
  return takenFolder(folder) ? { error: `${already(folder)}Choose another sandbox.` } : { name: called, folder };
}
