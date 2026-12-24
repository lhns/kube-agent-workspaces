// The plugin runs on the home server, which only shows the web app: it has no harness, and
// nothing there is isolated. The app no longer offers to start work there; this refuses it from
// anywhere else (ADR 0023). Requests for sandboxes pass through without reaching these hooks.
import type { PluginServerContext } from "@getpaseo/plugin/server";

const HOOKS = ["workspace.create.before", "agent.create.before", "terminal.create.before"] as const;

export default function contribute(server: PluginServerContext) {
  const refuse = () => {
    throw new Error("Nothing runs on this server. Create a project under Sandboxes.");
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
