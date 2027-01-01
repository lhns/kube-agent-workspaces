// paseo-config.json only seeds new volumes. What later images added to it goes into an older
// config.json too, but only where that file says nothing: what the user set stays.
"use strict";
const fs = require("fs");
const path = require("path");

const { HOME, PASEO_HOME } = process.env;
const paseoHome = PASEO_HOME || path.join(HOME, ".paseo");
const file = path.join(paseoHome, "config.json");
const seedFile = process.env.KAW_PASEO_SEED || "/etc/kaw/paseo-config.json";
putAsideUnreadable();
const config = JSON.parse(fs.readFileSync(file, "utf8"));
const before = JSON.stringify(config);

// A config.json Paseo can't read ends the container at every start: it is put aside, and a new one
// begins. Paseo's own reader decides, so that nothing it takes is touched.
function putAsideUnreadable() {
  const { parsePersistedConfigFile } = require("/opt/paseo/packages/server/dist/server/server/persisted-config.js");
  try {
    parsePersistedConfigFile(file, fs.readFileSync(file, "utf8"));
  } catch {
    const aside = `${file}.unreadable-${new Date().toISOString().replace(/[:.]/g, "-")}`;
    fs.renameSync(file, aside);
    write(file, require(seedFile));
    // Without the reason, which may quote the file and with it a key.
    console.error(`kaw: Paseo can't read config.json: it is now ${aside}, and a new one was begun`);
  }
}

// Paseo's built-in terminal profiles start the harnesses a second way, next to the agent tabs.
if (config.daemon?.terminalProfiles === undefined) {
  config.daemon = { ...config.daemon, terminalProfiles: [] };
}
// Paseo offers these harnesses, and the image doesn't have them.
for (const id of ["copilot", "pi", "antigravity", "mistral-vibe", "muse"]) {
  const provider = config.agents?.providers?.[id];
  // One the user switched, or told what to run, is theirs.
  if (provider?.enabled !== undefined || provider?.command !== undefined) continue;
  config.agents = { ...config.agents, providers: { ...config.agents?.providers, [id]: { ...provider, enabled: false } } };
}

// Agents that were working when the sandbox restarted continue.
const seed = require(seedFile).agents;
for (const key of ["resumeOnStartup", "resumePrompt"]) {
  if (config.agents?.[key] === undefined) config.agents = { ...config.agents, [key]: seed[key] };
}

// Renamed into place: a full disk must not leave half a file.
function write(target, value) {
  fs.writeFileSync(`${target}.tmp`, JSON.stringify(value, null, 2) + "\n", { mode: 0o600 });
  fs.renameSync(`${target}.tmp`, target);
}

if (JSON.stringify(config) !== before) write(file, config);
stopRestartLoop();

// An agent whose work kills the sandbox, say by running out of memory, would be resumed into
// doing it again, for as long as the model is paid. The third crash within an hour leaves the
// agents stopped. After a crash, unlike a stop, a working agent is still recorded as "running"
// without Paseo's resume flag; Paseo resumes none it doesn't find that way.
function stopRestartLoop() {
  const agents = path.join(paseoHome, "agents");
  if (!fs.existsSync(agents)) return;
  const crashed = [];
  for (const name of fs.readdirSync(agents, { recursive: true })) {
    if (!name.endsWith(".json")) continue;
    try {
      const record = JSON.parse(fs.readFileSync(path.join(agents, name), "utf8"));
      if (record.lastStatus === "running" && !record.resumeOnStartup) crashed.push([path.join(agents, name), record]);
    } catch {
      // Not a record Paseo can read either.
    }
  }
  if (crashed.length === 0) return;
  const log = path.join(paseoHome, "kaw-crashes.json");
  let times = [];
  try {
    times = JSON.parse(fs.readFileSync(log, "utf8")).filter((t) => Date.now() - t < 60 * 60 * 1000);
  } catch {
    // None yet.
  }
  times.push(Date.now());
  write(log, times);
  if (times.length < 3) return;
  for (const [target, record] of crashed) write(target, { ...record, lastStatus: "closed" });
  console.error(`kaw: ${times.length} crashes within an hour: agents are not resumed`);
}
