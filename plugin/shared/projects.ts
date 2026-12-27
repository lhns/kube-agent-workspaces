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

export { checkProject, freeName, placeFor, repositoryName, slug } from "./project-rules.ts";
