// Keeps the home server's saved hosts equal to the user's workspaces. It runs next to the
// session server, which is why it is a script: that image has node and the CLI.
//
// Entries it made carry metadata; it never changes or removes any other.
"use strict";

const { execFile } = require("node:child_process");
const { readFileSync } = require("node:fs");

const prefix = "workspaces.lhns.github.io/";
const MANAGED = prefix + "managed";
const NAME = prefix + "workspace";
const SERVER_ID = prefix + "server-id";
const ADDRESS = prefix + "address";

// plan compares the wanted workspaces with the saved hosts.
function plan(workspaces, hosts) {
  const mine = hosts.filter((h) => h.metadata?.[MANAGED] === "true");
  const keep = new Set();
  const add = [];
  for (const w of workspaces) {
    const fits = mine.filter(
      (h) =>
        h.metadata[NAME] === w.name &&
        h.metadata[SERVER_ID] === w.serverID &&
        h.metadata[ADDRESS] === w.address &&
        // The session server pins the identity it met first and never retries another.
        (!h.serverId || h.serverId === w.serverID) &&
        // Nor does it retry a duplicate, also after the other entry is gone.
        !(h.error?.code === "duplicate_host" && !hosts.some((o) => o !== h && o.serverId === w.serverID)),
    );
    const kept = fits.find((h) => h.status === "online") ?? fits[0];
    if (kept) keep.add(kept);
    // A workspace the user added by hand would make ours a duplicate.
    else if (!hosts.some((h) => !mine.includes(h) && h.serverId === w.serverID)) add.push(w);
  }
  return { remove: mine.filter((h) => !keep.has(h)).map((h) => h.registrationId), add };
}

function paseo(...args) {
  const argv = ["host", ...args, "--json", "--host", process.env.PASEO_ADDRESS || "127.0.0.1:6767"];
  return new Promise((resolve, reject) => {
    execFile(process.env.PASEO_BIN || "paseo", argv, { timeout: 60000 }, (error, stdout, stderr) => {
      if (error) return reject(new Error(`paseo host ${args[0]}: ${(stderr || stdout || error.message).trim()}`));
      try {
        resolve(JSON.parse(stdout));
      } catch {
        reject(new Error(`paseo host ${args[0]}: unexpected output`));
      }
    });
  });
}

async function sync(workspaces) {
  const { remove, add } = plan(workspaces, await paseo("ls"));
  for (const id of remove) {
    await paseo("rm", id);
    console.log(`removed ${id}`);
  }
  for (const w of add) {
    const meta = { [MANAGED]: "true", [NAME]: w.name, [SERVER_ID]: w.serverID, [ADDRESS]: w.address };
    const flags = Object.entries(meta).flatMap(([k, v]) => ["--meta", `${k}=${v}`]);
    await paseo("add", w.address, "--label", w.name, ...flags);
    console.log(`added ${w.name}`);
  }
}

async function main(file) {
  process.on("SIGTERM", () => process.exit(0));
  let last = "";
  let next = 0;
  let failure = "";
  for (;;) {
    try {
      // An unreadable file must not look like a user without workspaces.
      const content = readFileSync(file, "utf8");
      if (content !== last || Date.now() >= next) {
        await sync(JSON.parse(content).workspaces);
        last = content;
        next = Date.now() + 30000; // the user may have removed an entry
        failure = "";
      }
    } catch (error) {
      // Among them: the session server is not up yet.
      if (error.message !== failure) console.error(error.message);
      failure = error.message;
      next = 0;
    }
    await new Promise((resolve) => setTimeout(resolve, 3000));
  }
}

module.exports = { plan };
if (require.main === module) main(process.argv[2]);
