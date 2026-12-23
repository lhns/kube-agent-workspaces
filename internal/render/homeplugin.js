// Lists our plugin in the home server's config.json, which lives on the user's volume and holds
// their settings. It runs before the session server, which reads plugin sources only at start.
//
// Usage: node homeplugin.js [plugin directory]
"use strict";

const fs = require("node:fs");
const path = require("node:path");
const { isDeepStrictEqual } = require("node:util");

const ID = "kube-agent-workspaces";

// What Paseo 0.22.2 writes when there is no config.json: creating it must not lose that.
const defaults = () => ({
  version: 1,
  daemon: { listen: "127.0.0.1:6767", cors: { allowedOrigins: ["https://app.paseo.sh"] }, relay: { enabled: false } },
  app: { baseUrl: "https://app.paseo.sh" },
});

function setup(home, dir) {
  const file = path.join(home, "config.json");
  let text = "";
  try {
    text = fs.readFileSync(file, "utf8");
  } catch (error) {
    if (error.code !== "ENOENT") throw error;
  }
  // The image brings the plugin; the unpatched upstream image has none.
  const shipped = fs.existsSync(path.join(dir, "paseo-plugin.json"));
  if (!text && !shipped) return;
  const config = text ? JSON.parse(text) : defaults();
  const old = config.plugins?.[ID];
  if (shipped) {
    config.pluginsEnabled = true;
    // Whether they disabled it stays the user's choice.
    config.plugins = { ...config.plugins, [ID]: { source: "directory", path: dir, enabled: old?.enabled } };
  } else if (old) {
    delete config.plugins[ID];
  }
  // Compared as JSON: that is what drops an unset "enabled".
  if (text && isDeepStrictEqual(JSON.parse(JSON.stringify(config)), JSON.parse(text))) return;
  fs.mkdirSync(home, { recursive: true, mode: 0o700 });
  // A half written file would keep the session server from starting.
  fs.writeFileSync(file + ".kaw", JSON.stringify(config, null, 2) + "\n", { mode: 0o600 });
  fs.renameSync(file + ".kaw", file);
}

try {
  setup(process.env.PASEO_HOME || "/home/paseo/.paseo", process.argv[2] || "/opt/kaw/plugin");
} catch (error) {
  // The home server must start without the plugin rather than not at all.
  console.error(`kaw: the Workspaces plugin was not set up: ${error.message}`);
}
