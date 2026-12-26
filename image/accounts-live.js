// Brings a running sandbox to the current list of accounts: the files as at a start
// (litellm-setup.js), then Paseo rereads its config.json and asks OpenCode and omp for their
// models anew. OpenCode rereads its file itself, omp at every new chat. No running answer is
// touched: a process that has begun keeps what it started with.
// "again" as the argument: the last try failed half way, so whatever may be left is done.
"use strict";
const fs = require("fs");
const path = require("path");
const { execFileSync } = require("child_process");

const { HOME, PASEO_HOME } = process.env;
const home = PASEO_HOME || path.join(HOME, ".paseo");
const read = (file) => (fs.existsSync(file) ? fs.readFileSync(file, "utf8") : "");
const lists = { opencode: path.join(HOME, ".kaw/opencode.json"), omp: path.join(HOME, ".kaw/omp.json") };

const setup = () => execFileSync(process.execPath, [path.join(__dirname, "litellm-setup.js")], { stdio: ["ignore", "ignore", "inherit"] });

async function main(again) {
  const before = Object.fromEntries(Object.entries(lists).map(([id, file]) => [id, read(file)]));
  setup();
  const changed = Object.keys(lists).filter((id) => again || read(lists[id]) !== before[id]);

  // As Paseo's own command line connects.
  const { createLeanHostClient } = await import("/opt/paseo/packages/client/dist/node/lean.js");
  const { ownerEndpoint, listen } = JSON.parse(read(path.join(home, "paseo.pid")));
  const client = createLeanHostClient(ownerEndpoint ?? listen, {
    clientId: "kaw-accounts",
    clientType: "cli",
    appVersion: require("/opt/paseo/package.json").version,
    connectTimeoutMs: 15000,
    reconnect: { enabled: false },
  });
  try {
    await client.connect();
    for (let tries = 1; ; tries++) {
      const written = read(path.join(home, "config.json"));
      await client.reloadDaemonConfig();
      // Paseo may have saved a setting of the user over ours at the same moment.
      if (read(path.join(home, "config.json")) === written) break;
      if (tries === 3) throw new Error("config.json keeps changing");
      setup();
    }
    if (changed.length) await client.refreshProvidersSnapshot({ providers: changed });
  } finally {
    await client.close();
  }
}

main(process.argv[2] === "again").then(
  () => process.exit(0),
  (error) => {
    console.error(`kaw: the accounts were not brought up to date: ${error.message}`);
    process.exit(1);
  },
);
