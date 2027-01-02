// The user's own setup in this sandbox (ADR 0046): puts its files into the home and runs its
// script. What the platform asks and is told: docs/research/setup-api.md; that this file is in the
// image says that it does so. projects.js follows the setup while the sandbox runs;
// "setup.js once" lays the files out at the start and ends (entrypoint.sh).
//
// The one rule: a path is written or removed only if what is there is what was last put there, or
// if nothing is there and there is no note of ever having put something. Everything else stays.
// What is read from the home, and the setup itself, is believed no further than that.
"use strict";
const fs = require("fs");
const net = require("net");
const path = require("path");
const crypto = require("crypto");
const { spawn } = require("child_process");

const { HOME, KAW_SETUP_FILE, KAW_PATH, PATH } = process.env;
const setupFile = KAW_SETUP_FILE || "/etc/kaw/setup/setup.json";
const own = path.join(HOME, ".kaw/setup");
const recordFile = path.join(own, "record.json"); // projects.sh looks for it too
const platform = [".paseo", ".t3", ".kaw"];

const MOST = 1e6; // bytes of setup.json and of the record; a larger file in the home is never ours
const OUTPUT = 16 * 1024;
const PROXY_WAIT = 120_000;
// The page asks for a minute whether a change has arrived, also the one that took out the last file.
const LINGER = Number(process.env.KAW_SETUP_LINGER ?? 90_000);
const GONE = ""; // nothing is there
const OTHER = "other"; // something that no setup can put there

// Never an error's message: it may quote the setup.
const log = (text, error) => console.error(`kaw: setup: ${text}${error?.code ? ` (${error.code})` : ""}`);
const sha = (...parts) => parts.reduce((h, part) => h.update(part), crypto.createHash("sha256")).digest("hex").slice(0, 32);
const isDigest = (text) => typeof text === "string" && /^[0-9a-f]{0,32}$/.test(text);
const noRoom = (error) => error.code === "ENOSPC" || error.code === "EDQUOT";
const isObject = (value) => value !== null && typeof value === "object" && !Array.isArray(value);

// As internal/setup's Path: a path below the home that isn't the platform's.
function valid(file) {
  if (typeof file !== "string" || Buffer.byteLength(file) > 200 || file.startsWith("~")) return false;
  if (/[\p{Cc}\p{Cf}\p{Cs}\p{Zl}\p{Zp}]/u.test(file) || file.split("/").some((part) => ["", ".", ".."].includes(part))) return false;
  return !platform.includes(file.normalize("NFKC").toLowerCase().split("/")[0]);
}
const ancestors = (file) => file.split("/").slice(0, -1).map((_, i, parts) => parts.slice(0, i + 1).join("/"));

const stat = (file) => {
  try {
    return fs.lstatSync(file);
  } catch (error) {
    if (error.code === "ENOENT" || error.code === "ENOTDIR") return undefined;
    throw error;
  }
};

// A FIFO or a huge file where one of ours is expected must not hang or fill the helper.
function readSmall(file) {
  const fd = fs.openSync(file, fs.constants.O_RDONLY | fs.constants.O_NONBLOCK);
  try {
    const is = fs.fstatSync(fd);
    if (!is.isFile() || is.size > MOST) return undefined;
    return fs.readFileSync(fd);
  } finally {
    fs.closeSync(fd);
  }
}

// ---- The setup, as the platform shows it -------------------------------------------------

let setup; // {version, files: Map, script}; undefined: not known, so nothing is done
let seenAt; // which file that was read from

function parse(text) {
  const { version, files, script = "" } = JSON.parse(text);
  const entry = ([file, v]) =>
    valid(file) && isObject(v) && !ancestors(file).some((above) => Object.hasOwn(files, above)) &&
    (v.link !== undefined ? valid(v.link) && v.content === undefined : typeof v.content === "string" && !v.content.includes("\0"));
  const good = /^[0-9a-f]{32}$/.test(version) && isObject(files) && typeof script === "string" && !script.includes("\0") &&
    Object.keys(files).length <= 200 && Object.entries(files).every(entry);
  return good ? { version, files: new Map(Object.entries(files)), script } : undefined;
}

// read takes in a new setup.json and says whether there was one. One that is missing, half
// written or wrong is "not known", never "off".
function read() {
  let at;
  try {
    const is = fs.statSync(setupFile);
    at = `${is.ino}:${is.mtimeMs}:${is.size}`;
  } catch {
    setup = seenAt = undefined;
    return false;
  }
  if (at === seenAt) return false;
  seenAt = at;
  setup = undefined;
  try {
    const data = readSmall(setupFile);
    if (data) setup = parse(data.toString());
  } catch {
    // Said below.
  }
  if (!setup) log("setup.json can't be used");
  return true;
}

// ---- The record --------------------------------------------------------------------------

// paths: by path {next, was?}, what was put there; during a change the path is ours if it is either.
// script: the last run.
const record = { version: "", paths: new Map(), script: undefined };
let unsaved = false;
let full = false;

function load() {
  try {
    if (!stat(recordFile)?.isFile()) return;
    const kept = JSON.parse(readSmall(recordFile));
    for (const [file, note] of Object.entries(kept.paths ?? {}))
      if (valid(file) && isDigest(note?.next) && (note.was === undefined || isDigest(note.was))) record.paths.set(file, note);
    if (typeof kept.version === "string" && /^[0-9a-f]{0,32}$/.test(kept.version)) record.version = kept.version;
    if (isObject(kept.script)) record.script = kept.script;
  } catch (error) {
    // Nothing is ours then, so nothing is overwritten. One that is no record is removed, or
    // projects.sh would start the helper for it again and again.
    log("the record can't be read", error);
    if (error instanceof SyntaxError) fs.rmSync(recordFile, { force: true });
  }
}

// Renamed into place: a full disk or a kill must not leave half a file.
function place(file, make) {
  fs.mkdirSync(own, { recursive: true });
  const fresh = path.join(own, "new");
  fs.rmSync(fresh, { force: true, recursive: true });
  try {
    make(fresh);
    fs.renameSync(fresh, file);
  } catch (error) {
    fs.rmSync(fresh, { force: true });
    throw error;
  }
}

const empty = () => !record.paths.size && !record.script;

function save() {
  try {
    // Without a note there is no file, which is what projects.sh goes by. Removing needs no room.
    if (empty()) fs.rmSync(recordFile, { force: true });
    else
      place(recordFile, (fresh) => {
        const fd = fs.openSync(fresh, "w", 0o600);
        try {
          const { version, paths, script } = record;
          fs.writeFileSync(fd, JSON.stringify({ version, paths: Object.fromEntries(paths), script }));
          fs.fsyncSync(fd);
        } finally {
          fs.closeSync(fd);
        }
      });
    unsaved = false;
    return true;
  } catch (error) {
    unsaved = true;
    full ||= noRoom(error);
    log("the record wasn't saved", error);
    return false;
  }
}

// ---- The home ----------------------------------------------------------------------------

const below = (dir, of) => dir === of || dir.startsWith(of + path.sep);
const realOr = (file) => {
  try {
    return fs.realpathSync(file);
  } catch {
    return undefined;
  }
};

// parentOf is where the folder of a path really is, links followed, or undefined where nothing may
// be written: out of the home, into a folder of the platform's, or through a file or a dead link.
function parentOf(file) {
  try {
    return walk(file);
  } catch {
    // A folder that can't be entered must not hold up the other files.
    return undefined;
  }
}
function walk(file) {
  const home = fs.realpathSync(HOME);
  let dir = home;
  for (const part of file.split("/").slice(0, -1)) {
    const next = path.join(dir, part);
    const is = stat(next);
    if (!is) dir = next;
    else if (is.isSymbolicLink()) {
      dir = realOr(next);
      if (!dir || !stat(dir)?.isDirectory()) return undefined;
    } else if (is.isDirectory()) dir = next;
    else return undefined;
  }
  const ours = platform.flatMap((name) => [path.join(home, name), realOr(path.join(home, name)) ?? []].flat());
  return below(dir, home) && !ours.some((folder) => below(dir, folder)) ? dir : undefined;
}

// What a link of the setup says on disk: relative, from where it really is.
const linkText = (parent, link) => path.relative(parent, path.join(fs.realpathSync(HOME), link)) || ".";

// Folders with nothing but folders in them count as nothing.
const hollow = (dir) => fs.readdirSync(dir, { withFileTypes: true }).every((e) => e.isDirectory() && hollow(path.join(dir, e.name)));
function removeHollow(dir) {
  for (const e of fs.readdirSync(dir)) removeHollow(path.join(dir, e));
  fs.rmdirSync(dir); // fails for a file
}

const digest = (parent, v) => {
  if (!v) return GONE;
  return v.link !== undefined ? sha("l", linkText(parent, v.link)) : sha(v.executable ? "x" : "f", v.content);
};

// look names what is at a path now.
function look(file) {
  try {
    const parent = parentOf(file);
    if (parent === undefined) return OTHER;
    const at = path.join(parent, path.basename(file));
    const is = stat(at);
    if (!is) return GONE;
    if (is.isDirectory()) return hollow(at) ? GONE : OTHER;
    if (is.isSymbolicLink()) return sha("l", fs.readlinkSync(at));
    if (!is.isFile()) return OTHER;
    const data = is.size <= MOST ? readSmall(at) : undefined;
    return data ? sha(is.mode & 0o100 ? "x" : "f", data) : sha("big", `${is.size} ${is.mtimeMs} ${is.ino}`);
  } catch (error) {
    log("something in the home can't be read", error);
    return OTHER;
  }
}

function write(file, v) {
  const parent = parentOf(file);
  if (parent === undefined) throw new Error("not a place for it");
  const target = path.join(parent, path.basename(file));
  if (!v) {
    fs.rmSync(target, { force: true });
    for (let dir = path.dirname(path.join(HOME, file)); dir !== path.join(HOME); dir = path.dirname(dir)) {
      try {
        fs.rmdirSync(dir);
      } catch {
        break;
      }
    }
    return;
  }
  fs.mkdirSync(parent, { recursive: true });
  if (stat(target)?.isDirectory()) removeHollow(target);
  place(target, (fresh) => {
    if (v.link !== undefined) fs.symlinkSync(linkText(parent, v.link), fresh);
    else fs.writeFileSync(fresh, v.content, { mode: v.executable ? 0o755 : 0o644 });
  });
}

// ---- Putting the files where the setup wants them -------------------------------------------

let kept = [];

const wanted = (file) => {
  const v = setup.files.get(file);
  const parent = v && parentOf(file);
  return [v, v && parent === undefined ? undefined : digest(parent, v)];
};

function put(changes) {
  const before = new Map(changes.map(({ file }) => [file, record.paths.get(file)]));
  for (const { file, is, to } of changes) record.paths.set(file, { was: is, next: to });
  const noted = save();
  for (const { file, v, is, to } of changes) {
    try {
      // Nothing is written that the record on disk doesn't know of. Taking away needs no room.
      if (!noted && to !== GONE) throw Object.assign(new Error("no note"), { code: full ? "ENOSPC" : undefined });
      // Looked again right before: a program may have written meanwhile.
      if (look(file) !== is) throw new Error("changed meanwhile");
      write(file, v);
      if (to === GONE) record.paths.delete(file);
      else record.paths.set(file, { next: to });
    } catch (error) {
      if (before.get(file)) record.paths.set(file, before.get(file));
      else record.paths.delete(file);
      if (noRoom(error)) full = true;
      else kept.push({ path: file, why: "blocked", seen: "" });
    }
  }
  save();
}

function pass(files) {
  const changes = [];
  let noted = false;
  const forget = (file) => (noted = record.paths.delete(file) || noted);
  for (const file of files) {
    const [v, to] = wanted(file);
    // A link of the setup is where our file was: it is gone, and what the link shows isn't it.
    if (!v && ancestors(file).some((above) => setup.files.has(above) && stat(path.join(HOME, above))?.isSymbolicLink())) {
      forget(file);
      continue;
    }
    const is = look(file);
    const note = record.paths.get(file);
    const ours = (digest) => note !== undefined && (digest === note.next || digest === note.was);
    if (is === to) {
      if (to === GONE) forget(file);
      else if (ours(to) && (note.next !== to || note.was !== undefined)) {
        record.paths.set(file, { next: to });
        noted = true;
      }
    } else if (is === OTHER || to === undefined) {
      // Taken out of the setup, and what is there now isn't a file: nothing of ours is left.
      if (v) kept.push({ path: file, why: "blocked", seen: "" });
      else forget(file);
    } else if (note ? ours(is) : is === GONE) changes.push({ file, v, is, to });
    else kept.push({ path: file, why: !note ? "there" : is === GONE ? "deleted" : "changed", seen: is });
  }
  if (changes.length) put(changes);
  else if (noted) save();
}

// apply does all that may be done for the setup as it is known, and notes what stays as it is.
function apply() {
  if (!setup) return;
  kept = [];
  full = false;
  // Taking away first, so that a link can become a folder and back.
  pass([...record.paths.keys()].filter((file) => !setup.files.has(file)).sort().reverse());
  pass([...setup.files.keys()].sort());
  kept.sort((a, b) => (a.path < b.path ? -1 : 1));
  if (record.version !== setup.version) {
    record.version = setup.version;
    unsaved = true;
  }
  if (unsaved) save();
}

// The old file stays under ~/.kaw/setup/replaced, and no earlier one there is written over.
function aside(file, from) {
  const fold = path.join(own, "replaced");
  // An older one may be where a folder should be, also a link that leads elsewhere: not through it.
  const inTheWay = ancestors(file).some((above) => stat(path.join(fold, above))?.isDirectory() === false);
  let to = path.join(fold, inTheWay ? `${sha(file)}-${path.basename(file)}`.slice(0, 80) : file);
  fs.mkdirSync(path.dirname(to), { recursive: true });
  for (let n = 2, first = to; stat(to); n++) to = `${first}.~${n}~`;
  try {
    // A second name for it, which needs no room. Until the new one is renamed over it, it stays.
    fs.linkSync(from, to);
  } catch {
    if (fs.lstatSync(from).isSymbolicLink()) fs.symlinkSync(fs.readlinkSync(from), to);
    else {
      try {
        fs.copyFileSync(from, to);
      } catch (error) {
        fs.rmSync(to, { force: true });
        throw error;
      }
    }
  }
}

// replace puts the user's file in place of the sandbox's, if that is still what they were told.
// false: it isn't, and nothing is done.
function replace(file, seen) {
  apply();
  if (!kept.some((k) => k.path === file && k.why !== "blocked" && k.seen === seen)) return false;
  const [v, to] = wanted(file);
  const note = record.paths.get(file);
  try {
    if (seen !== GONE) aside(file, path.join(parentOf(file), path.basename(file)));
    // Without "was": what this didn't get to do is not done later by itself.
    record.paths.set(file, { next: to });
    if (!save() && to !== GONE) throw Object.assign(new Error("no note"), { code: full ? "ENOSPC" : undefined });
    if (look(file) !== seen) throw new Error("changed meanwhile");
    write(file, v);
  } catch (error) {
    if (note) record.paths.set(file, note);
    else record.paths.delete(file);
    save();
    if (!noRoom(error)) {
      log("a file wasn't replaced", error);
      return false;
    }
    full = true;
    return true;
  }
  apply();
  return true;
}

// ---- The script ------------------------------------------------------------------------------

let running; // {child?, began, output}: the run that is going on
let draining = 0; // runs whose output something still holds

// The sandbox's proxy starts at the same time as the sandbox: a script begun before it is there
// would fail for nothing.
async function proxyThere(run) {
  let url;
  try {
    url = new URL(process.env.HTTPS_PROXY);
  } catch {
    return;
  }
  const port = Number(url.port) || (url.protocol === "https:" ? 443 : 80);
  const host = url.hostname.replace(/^\[|\]$/g, "");
  while (running === run && Date.now() - run.began < PROXY_WAIT) {
    const there = await new Promise((resolve) => {
      const socket = net.connect({ host, port, timeout: 2000 });
      const end = (reached) => {
        socket.destroy();
        resolve(reached);
      };
      socket.on("connect", () => end(true)).on("error", () => end(false)).on("timeout", () => end(false));
    });
    if (there) return;
    await new Promise((resolve) => setTimeout(resolve, 1000));
  }
}

const tail = (output, data) => Buffer.concat([output, data.subarray(-OUTPUT)]).subarray(-OUTPUT);
// Bytes that aren't text become longer as text.
const shown = (output) => {
  const data = Buffer.from(output.toString());
  return data.subarray(-OUTPUT).toString().replace(/^\uFFFD+/, "");
};
const seconds = (run) => Math.max(0, Math.round((Date.now() - run.began) / 1000));

function stop() {
  const run = running;
  running = undefined;
  if (run?.child && run.child.exitCode === null && run.child.signalCode === null) {
    try {
      process.kill(-run.child.pid, "SIGKILL");
    } catch {
      // Ended already.
    }
  }
}

function ended(run, state) {
  if (running !== run) return;
  running = undefined;
  Object.assign(record.script, { state, seconds: seconds(run), output: shown(run.output) });
  delete record.script.waiting;
  save();
  log(`the script ${state === "done" ? "is done" : state}`);
}

function start(run, file) {
  // A group of its own without a terminal, so that it can be stopped and can't ask.
  const child = spawn("/usr/bin/nice", ["-n", "19", "/bin/bash", file], {
    detached: true,
    cwd: HOME,
    stdio: ["ignore", "pipe", "pipe"],
    env: { ...process.env, PATH: KAW_PATH || PATH, KAW_PATH: undefined },
  });
  run.child = child;
  draining++;
  // Read also after the end, as what it left running would otherwise die writing.
  const add = (data) => {
    if (running === run) run.output = tail(run.output, data);
  };
  child.stdout.on("data", add);
  child.stderr.on("data", add);
  child.on("close", () => draining--);
  child.on("error", (error) => {
    log("the script can't be started", error);
    ended(run, "failed");
  });
  // It has ended when bash ends; a moment for what is still in the pipes.
  child.on("exit", (code, signal) => {
    setTimeout(() => ended(run, code === 0 ? "done" : signal === "SIGKILL" || code === 137 ? "killed" : "failed"), 200);
  });
}

// begin runs the script as it is now, once it is noted that it did.
function begin() {
  const previous = record.script;
  const began = Date.now();
  record.script = { text: sha(setup.script), state: "running", since: new Date(began).toISOString(), seconds: 0, output: "", waiting: true };
  const file = path.join(own, "script.sh");
  try {
    if (!save()) throw Object.assign(new Error("no note"), { code: full ? "ENOSPC" : undefined });
    stop();
    place(file, (fresh) => fs.writeFileSync(fresh, setup.script, { mode: 0o600 }));
  } catch (error) {
    full ||= noRoom(error);
    log("the script wasn't begun", error);
    record.script = running ? previous : undefined;
    save();
    return;
  }
  const run = (running = { began, output: Buffer.alloc(0) });
  proxyThere(run).then(() => {
    if (running !== run) return;
    delete record.script.waiting;
    save();
    start(run, file);
  });
}

// The script runs when its text isn't the one last begun here. A setup that is off has none.
function script() {
  if (!setup) return;
  const text = setup.script ? sha(setup.script) : undefined;
  if (record.script?.text === text) return;
  if (text) return begin();
  stop();
  record.script = undefined;
  save();
}

// ---- Following the setup ---------------------------------------------------------------------

let retryAt = 0;
let neededAt = -Infinity;

// tick looks for a new setup.json and does what it asks. It says whether anything is left to do.
function tick() {
  try {
    if (read() || ((full || unsaved) && Date.now() >= retryAt)) {
      retryAt = Date.now() + 10_000;
      apply();
      script();
    }
  } catch (error) {
    log("something went wrong", error);
  }
  // As projects.sh sees it, so that it doesn't start again what has just ended.
  // A setup.json that can't be used is waited on, for the same reason.
  const waits = seenAt !== undefined && !setup;
  if (!empty() || draining > 0 || waits || Boolean(setup && (setup.files.size || setup.script))) neededAt = performance.now();
  return performance.now() - neededAt < LINGER;
}

function answer() {
  const last = record.script;
  return {
    version: record.version,
    full,
    kept: kept.slice(0, 1000),
    script: last && {
      state: last.state,
      since: last.since,
      seconds: running ? seconds(running) : last.seconds,
      output: running ? shown(running.output) : last.output,
    },
  };
}

// handle answers what is asked below /setup, and says whether it was that. Never with 404 or
// 405, which would say that the image can't do it.
function handle(request, response) {
  const { method, url } = request;
  if (url !== "/setup" && !url.startsWith("/setup/")) return false;
  const reply = (status) => {
    response.writeHead(status, { "Content-Type": "application/json" }).end(status === 200 ? JSON.stringify(answer()) : "{}");
  };
  const act = (body) => {
    try {
      const asked = method === "POST" ? JSON.parse(body) : undefined;
      // A setup.json that is read here isn't new to tick any more: it is followed here too.
      const fresh = read();
      const refuse = (status) => {
        if (fresh) {
          apply();
          script();
        }
        reply(status);
      };
      if (method === "GET" && url === "/setup") {
        apply();
        script();
        return reply(200);
      }
      if (method === "POST" && url === "/setup/run") {
        if (!setup || asked.version !== setup.version) return refuse(409);
        apply();
        if (setup.script) begin();
        else script();
        return reply(200);
      }
      if (method === "POST" && url === "/setup/replace") {
        const done = replace(asked.path, asked.seen);
        script();
        return reply(done ? 200 : 409);
      }
      refuse(400);
    } catch (error) {
      log("a request failed", error);
      reply(500);
    }
  };
  let body = "";
  request.on("data", (data) => {
    body += data;
    if (body.length > 4096) request.destroy();
  });
  request.on("end", () => act(body));
  return true;
}

load();

module.exports = {
  handle,
  tick,
  // The helper is new: what ran when it ended is not begun again by itself, as it may be why.
  serve() {
    if (record.script?.state !== "running") return;
    if (record.script.waiting) record.script = undefined;
    else record.script.state = "interrupted";
    save();
  },
};

if (require.main === module && process.argv[2] === "once") {
  try {
    read();
    apply();
  } catch (error) {
    log("the files weren't laid out", error);
  }
}
