// The plugin runs on the home server, which only shows the web app: it has no harness, and
// nothing there is isolated. The app no longer offers to start work there; this refuses it from
// anywhere else (ADR 0023). Requests for sandboxes pass through without reaching these hooks.
// It also adds projects to sandboxes (ADR 0034).
import { homedir } from "node:os";
import { join } from "node:path";
import type { PluginServerContext } from "@getpaseo/plugin/server";
import { createProjects } from "./server/projects.ts";
import { projectsAdd, projectsForget, projectsRetry, projectsState } from "./shared/projects.ts";

const HOOKS = ["workspace.create.before", "agent.create.before", "terminal.create.before"] as const;

function guard(server: PluginServerContext): () => void {
  const refuse = () => {
    throw new Error("Nothing runs on this server. Create a project and choose a sandbox for it.");
  };
  try {
    const offs = HOOKS.map((hook) => server.addHook(hook, refuse));
    return () => offs.forEach((off) => off());
  } catch (error) {
    // Only a second line of defence: without it the Sandboxes screen must still work.
    console.error("kaw: the home server is not guarded", error);
    return () => {};
  }
}

export default function contribute(server: PluginServerContext) {
  const unguard = guard(server);
  const projects = createProjects({ file: join(process.env.PASEO_HOME || join(homedir(), ".paseo"), "kaw-projects.json") });
  server.handle(projectsState, ({ fresh }, { paseo }) => projects.state(paseo, fresh));
  server.handle(projectsAdd, (input, { paseo }) => projects.add(paseo, input));
  server.handle(projectsRetry, async ({ id, kind, accessChanged }, { paseo }) => (await projects.retry(paseo, id, kind, accessChanged), {}));
  server.handle(projectsForget, async ({ id }, { paseo }) => (await projects.forget(paseo, id), {}));
  return () => {
    projects.stop();
    unguard();
  };
}
