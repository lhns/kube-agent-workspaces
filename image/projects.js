// Makes the projects on the platform's list (ADR 0041), one at a time: an empty folder, a clone or
// a folder that is there, which is then added to every session server of the sandbox. What was
// done is kept on the home volume, so that a restart goes on and repeats nothing: a project that
// is removed later doesn't come back.
// Tells how far it is on a port that only the gateway reaches, by the network. Nothing it says is
// secret or believed, as an agent could say it too.
// Also follows the owner's setup (setup.js), on the same port. Ends when the list is empty and
// there is nothing of a setup; projects.sh starts it again. The list is read anew instead of
// watched: in gVisor no event tells of a change from outside.
"use strict";
const fs = require("fs");
const http = require("http");
const path = require("path");
const { spawn } = require("child_process");
const setup = require("./setup");

const { HOME, KAW_PROJECTS_FILE, KAW_PROJECTS_PORT } = process.env;
const listFile = KAW_PROJECTS_FILE || "/etc/kaw/projects/projects.json";
const recordFile = path.join(HOME, ".kaw/projects.json");
const parent = "/workspace";
// Brought by the image of the second interface (second-ui/box).
const secondServer = "/opt/second-ui/add-project";

const SECOND = 1000;
const CLONE_MOST = 300 * SECOND; // as Paseo's own
// How long a new proxy gets to be there, and a server to start.
const SETTLING = 120 * SECOND;
const STARTING = 300 * SECOND;

const log = (text) => console.error(`kaw: projects: ${text}`);
const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

class Failure extends Error {
  constructor(code, text = "") {
    super(text || code);
    this.code = code;
  }
}

// By ID: {attempt, state, code?, text?, noBranch?, made?}. "made": the folder is this
// project's own.
let records = {};
try {
  const kept = JSON.parse(fs.readFileSync(recordFile, "utf8"));
  if (kept && typeof kept === "object") records = kept;
} catch {
  // Missing or broken: nothing was done.
}

function save() {
  try {
    fs.mkdirSync(path.dirname(recordFile), { recursive: true });
    // Renamed into place: a full disk must not leave half a file.
    fs.writeFileSync(`${recordFile}.new`, JSON.stringify(records));
    fs.renameSync(`${recordFile}.new`, recordFile);
  } catch (error) {
    log(`the record wasn't saved: ${error.message}`);
  }
}

// run resolves to {code, out}; out is all the command said, cut. It ends with its children when
// the signal comes or the time is over.
function run(command, args, { signal, timeout, env } = {}) {
  return new Promise((resolve, reject) => {
    if (signal.aborted) return reject(new Failure("other", "taken off the list"));
    const child = spawn(command, args, { detached: true, stdio: ["ignore", "pipe", "pipe"], env: { ...process.env, ...env } });
    let out = "";
    let late = false;
    const kill = () => {
      try {
        process.kill(-child.pid, "SIGKILL");
      } catch {
        // Ended already.
      }
    };
    const timer = setTimeout(() => {
      late = true;
      kill();
    }, timeout);
    signal.addEventListener("abort", kill, { once: true });
    const add = (data) => (out = (out + data).slice(-16384));
    child.stdout.on("data", add);
    child.stderr.on("data", add);
    const end = () => {
      clearTimeout(timer);
      signal.removeEventListener("abort", kill);
    };
    child.on("error", (error) => {
      end();
      reject(error);
    });
    child.on("close", (code) => {
      end();
      if (signal.aborted) reject(new Failure("other", "taken off the list"));
      else if (late) reject(new Failure("timeout"));
      else resolve({ code, out });
    });
  });
}

// Why a clone failed, as plugin/server/failure.ts reads git's text.
function failure(text) {
  const fatal = text.split("\n").findLast((line) => line.startsWith("fatal:"));
  const said = fatal ? fatal.slice("fatal:".length).trim() : text.trim();
  const code = [
    [/could not read Username for|Authentication failed for/, "signin"],
    // The proxy's answers: the host or path isn't open, and it couldn't reach the server.
    [/response 403|error: 403|Could not resolve host/, "blocked"],
    [/response 502|error: 502|Failed to connect to|Couldn't connect to server/, "unreachable"],
    [/not found/i, "notfound"],
  ].find(([pattern]) => pattern.test(text))?.[1];
  return new Failure(code ?? "other", said);
}
// Every connection goes to the proxy, which starts at the same time as the sandbox.
const noProxyYet = (text) => /Failed to connect to|Couldn't connect to server|Could not resolve proxy/.test(text);

const aside = (id) => path.join(parent, `.clone-${id}`);
const stat = (file) => fs.lstatSync(file, { throwIfNoEntry: false });
const git = (args, options) =>
  run("/usr/bin/git", args, { ...options, env: { GIT_TERMINAL_PROMPT: "0", GIT_ALLOW_PROTOCOL: "https", LC_ALL: "C" } });

async function switchBranch(folder, branch, signal) {
  if (!branch) return false;
  return (await git(["-C", folder, "checkout", branch, "--"], { signal, timeout: 60 * SECOND })).code !== 0;
}

// Clones aside and then renames, so that a broken clone is never taken for a finished one.
async function clone(entry, record, folder, signal) {
  const beside = aside(entry.id);
  const clear = () => fs.rmSync(beside, { recursive: true, force: true });
  // An empty folder is what a sandbox's own clone leaves behind when it fails.
  const free = () => {
    const there = stat(folder);
    return !there || (there.isDirectory() && fs.readdirSync(folder).length === 0);
  };
  if (record.made && !free() && !stat(beside)) return;
  record.made = false;
  try {
    // Not kept: at the next start the proxy is new again.
    const began = Date.now();
    save();
    for (;;) {
      if (!free()) throw new Failure("exists");
      clear();
      const { code, out } = await git(["clone", "--", entry.url, beside], { signal, timeout: CLONE_MOST });
      if (code === 0) break;
      const settling = (entry.accessChanged || noProxyYet(out)) && Date.now() - began < SETTLING;
      if (!settling) throw failure(out);
      await pause(5 * SECOND);
      if (signal.aborted) return;
    }
    record.noBranch = await switchBranch(beside, entry.branch, signal);
    record.made = true;
    save();
    try {
      fs.renameSync(beside, folder);
    } catch (error) {
      record.made = false;
      throw ["ENOTEMPTY", "EEXIST", "ENOTDIR"].includes(error.code) ? new Failure("exists") : error;
    }
  } finally {
    clear();
  }
}

function makeFolder(record, folder) {
  if (stat(folder)) {
    if (record.made) return;
    throw new Failure("exists");
  }
  record.made = true;
  save();
  fs.mkdirSync(folder);
}

async function addToPaseo(entry, folder, signal) {
  const paseo = async (...args) => {
    const { code, out } = await run("/usr/local/bin/paseo", ["project", ...args], { signal, timeout: 60 * SECOND });
    if (code !== 0) throw new Failure("other", out.trim());
    return out;
  };
  // One that is there already is given back.
  const out = await paseo("create", "--json", "--", folder);
  const { projectId, name } = JSON.parse(out.slice(out.indexOf("{")));
  if (name !== entry.name) await paseo("rename", "--json", "--", projectId, entry.name);
}

async function addToSecond(entry, folder, signal) {
  const { code, out } = await run(secondServer, [folder, entry.name], { signal, timeout: 90 * SECOND });
  if (code !== 0) throw new Failure("other", out.trim());
}

async function make(entry, record, signal) {
  const folder = path.join(parent, entry.folder);
  // Never out of /workspace, whatever the list says.
  if (path.dirname(folder) !== parent) throw new Failure("other", "not a folder of the workspace");
  if (entry.kind === "clone") await clone(entry, record, folder, signal);
  else if (entry.kind === "folder") makeFolder(record, folder);
  else {
    if (!fs.statSync(folder, { throwIfNoEntry: false })?.isDirectory()) throw new Failure("other", `There is no folder ${folder}.`);
    record.noBranch = await switchBranch(folder, entry.branch, signal);
  }
  for (const add of [addToPaseo, ...(stat(secondServer) ? [addToSecond] : [])]) {
    // The servers start together with this.
    for (const began = Date.now(); !signal.aborted; await pause(3 * SECOND)) {
      try {
        await add(entry, folder, signal);
        break;
      } catch (error) {
        if (Date.now() - began >= STARTING) throw error;
      }
    }
  }
}

async function work(entry, record, signal) {
  record.state = "working";
  save();
  let result;
  try {
    await make(entry, record, signal);
    result = { state: "done" };
  } catch (error) {
    result = { state: "failed", code: error instanceof Failure ? error.code : "other", text: error.message.slice(0, 300) };
  }
  if (signal.aborted) return;
  Object.assign(record, result);
  save();
  log(`${entry.folder}: ${result.state}${result.code ? `, ${result.code}` : ""}`);
}

let list = [];
let job;

// What a clone left that was killed with the sandbox goes with it.
function forget(id) {
  delete records[id];
  if (job?.id !== id) fs.rmSync(aside(id), { recursive: true, force: true });
}

// What the list says no more is stopped and forgotten; the first one not tried yet is begun.
// Says whether there is anything to stay for.
function step() {
  let text = "";
  try {
    text = fs.readFileSync(listFile, "utf8");
  } catch (error) {
    // A sandbox with only a setup has none.
    if (error.code !== "ENOENT") throw error;
  }
  // No list is not an empty one, which would forget what was done.
  if (!text.trim()) return list.length > 0 || Boolean(job);
  const listed = JSON.parse(text);
  if (!listed.length && !job) {
    list = listed;
    if (Object.keys(records).length) {
      Object.keys(records).forEach(forget);
      save();
    }
    return false;
  }
  list = listed;
  const now = new Map(list.map((entry) => [entry.id, entry]));
  let changed = false;
  for (const id of Object.keys(records)) {
    if (now.has(id)) continue;
    forget(id);
    changed = true;
  }
  for (const entry of list) {
    const old = records[entry.id];
    if (old?.attempt === entry.attempt) continue;
    // What it made before stays its own.
    records[entry.id] = { attempt: entry.attempt, state: "waiting", made: old?.made };
    changed = true;
  }
  if (changed) save();
  if (job && records[job.id] !== job.record) job.stop.abort();
  if (job) return true;
  const entry = list.find(({ id }) => ["waiting", "working"].includes(records[id].state));
  if (entry) {
    const stop = new AbortController();
    job = { id: entry.id, record: records[entry.id], stop };
    work(entry, job.record, stop.signal).finally(() => (job = undefined));
  }
  return true;
}

const report = () =>
  JSON.stringify({
    projects: list.map(({ id, attempt }) => {
      const { state, code, text, noBranch } = records[id] ?? {};
      return { id, attempt, state, code, text, noBranch };
    }),
  });

const server = http.createServer((request, response) => {
  if (setup.handle(request, response)) return;
  if (request.method !== "GET") return response.writeHead(405).end();
  response.writeHead(200, { "Content-Type": "application/json" }).end(report());
});
server.on("error", (error) => {
  log(`can't tell how far it is: ${error.message}`);
  setTimeout(listen, 10 * SECOND);
});
const listen = () => server.listen(Number(KAW_PROJECTS_PORT) || 3775);

function round() {
  let projects = true;
  try {
    projects = step();
  } catch (error) {
    log(error.message);
  }
  if (!setup.tick() && !projects) process.exit(0);
}
setup.serve();
round();
listen();
setInterval(round, SECOND);
