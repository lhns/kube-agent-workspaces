// Projects are in both servers of the sandbox, wherever they were made (F1, ADR 0043). Only adding
// is carried over, and once: what was in both is kept on the home volume, so a project removed in
// one interface neither comes back there nor goes in the other. A project that is in neither any
// more is forgotten, and counts as new when it is made again.
// Looking costs next to nothing while nothing happens: a server is asked only once its own file
// has changed. The commands take a second each and run only after a change.
"use strict";
const fs = require("fs");
const http = require("http");
const path = require("path");
const { execFile } = require("child_process");

const { HOME, PASEO_HOME, T3CODE_HOME, PASEO_LISTEN, KAW_SECOND_UI_PORT, KAW_PROJECTS_FILE } = process.env;
const paseoHome = PASEO_HOME || path.join(HOME, ".paseo");
const secondHome = T3CODE_HOME || path.join(HOME, ".t3");
const recordFile = path.join(HOME, ".kaw/same-projects.json");
// What the platform's own helper is making (image/projects.js).
const askedFile = KAW_PROJECTS_FILE || "/etc/kaw/projects/projects.json";
const madeFile = path.join(HOME, ".kaw/projects.json");

const SECOND = 1000;
const EVERY = 2 * SECOND;
const LONGEST = 300 * SECOND;

const run = (command, args) =>
  new Promise((resolve, reject) =>
    execFile(command, args, { timeout: 90 * SECOND, maxBuffer: 1 << 22 }, (error, out, said) =>
      error ? reject(new Error((said || error.message).trim().slice(0, 300))) : resolve(out),
    ),
  );

// To a server in this sandbox, never through a proxy.
const agent = new http.Agent();
function ask(port, at, { form, token } = {}) {
  return new Promise((resolve, reject) => {
    const headers = { ...(token && { Authorization: `Bearer ${token}` }), ...(form && { "Content-Type": "application/x-www-form-urlencoded" }) };
    const request = http.request({ host: "127.0.0.1", port, path: at, agent, method: form ? "POST" : "GET", headers, timeout: 10 * SECOND }, (response) => {
      let body = "";
      response.setEncoding("utf8").on("data", (data) => (body += data));
      response.on("error", reject).on("end", () => {
        if (response.statusCode === 200) return resolve(body);
        reject(Object.assign(new Error(`${at}: status ${response.statusCode}`), { status: response.statusCode }));
      });
    });
    request.on("timeout", () => request.destroy(new Error(`${at}: no answer`))).on("error", reject);
    request.end(form && new URLSearchParams(form).toString());
  });
}

const mark = (...files) =>
  files
    .map((file) => fs.statSync(file, { throwIfNoEntry: false }))
    .map((s) => s && `${s.ino} ${s.size} ${s.mtimeMs}`)
    .join("|");
function read(file, otherwise) {
  try {
    return JSON.parse(fs.readFileSync(file, "utf8")) ?? otherwise;
  } catch {
    return otherwise;
  }
}
// One folder may be written in two ways.
function real(folder) {
  try {
    return fs.realpathSync(folder);
  } catch {
    return path.resolve(folder);
  }
}

const paseoPort = Number(String(PASEO_LISTEN || "").split(":").pop()) || 6767;
const secondPort = Number(KAW_SECOND_UI_PORT) || 3773;

// Each: what changes with its projects, its projects {folder, name, hidden?}, and adding one.
const paseo = {
  name: "Paseo",
  mark: () => mark(path.join(paseoHome, "projects/projects.json")),
  async list() {
    // Cheaper than a command that finds no server.
    await ask(paseoPort, "/api/health");
    const out = await run("/usr/local/bin/paseo", ["project", "ls", "--json"]);
    return JSON.parse(out.slice(out.indexOf("["))).map((p) => ({ folder: p.path, name: p.name }));
  },
  async add({ folder, name }) {
    const out = await run("/usr/local/bin/paseo", ["project", "create", "--json", "--", folder]);
    const made = JSON.parse(out.slice(out.indexOf("{")));
    if (made.name !== name) await run("/usr/local/bin/paseo", ["project", "rename", "--json", "--", made.projectId, name]);
  },
};
let token;
const second = {
  name: "the second interface",
  mark() {
    const folder = path.join(secondHome, "userdata");
    // Whatever version of it: the database and what isn't written into it yet.
    return mark(...fs.readdirSync(folder).filter((f) => /\.sqlite(-wal)?$/.test(f)).sort().map((f) => path.join(folder, f)));
  },
  async list() {
    // As the gateway signs in (internal/gateway/secondui.go), for reading only.
    token ??= JSON.parse(
      await ask(secondPort, "/oauth/token", {
        form: {
          grant_type: "urn:ietf:params:oauth:grant-type:token-exchange",
          subject_token: "kaw-gateway",
          subject_token_type: "urn:t3:params:oauth:token-type:environment-bootstrap",
          requested_token_type: "urn:ietf:params:oauth:token-type:access_token",
          scope: "orchestration:read",
        },
      }),
    ).access_token;
    try {
      const { projects } = JSON.parse(await ask(secondPort, "/api/projects", { token }));
      return projects
        .filter((p) => !p.deletedAt)
        .map((p) => ({ folder: p.workspaceRoot, name: p.title, hidden: Boolean(p.archivedAt) }));
    } catch (error) {
      if (error.status === 401) token = undefined;
      throw error;
    }
  },
  add: ({ folder, name }) => run("/opt/second-ui/add-project", [folder, name]),
};

// The folders projects.js is still busy with: it adds them to both itself, with their names.
function busy() {
  const made = read(madeFile, {});
  return new Set(
    [].concat(read(askedFile, [])).flatMap((p) => {
      const { attempt, state } = made[p.id] ?? {};
      return attempt === p.attempt && ["done", "failed"].includes(state) ? [] : [real(path.join("/workspace", p.folder))];
    }),
  );
}

// Not a server's own folders, such as its worktrees and its chats without a project.
const inside = (folder, home) => `${folder}/`.startsWith(`${real(home)}/`);
const own = (folder) => inside(folder, paseoHome) || inside(folder, secondHome);

let both = new Set([].concat(read(recordFile, [])));
function save(next) {
  if (next.size === both.size && [...next].every((f) => both.has(f))) return;
  fs.mkdirSync(path.dirname(recordFile), { recursive: true });
  // Renamed into place: a full disk must not leave half a file.
  fs.writeFileSync(`${recordFile}.new`, JSON.stringify([...next]));
  fs.renameSync(`${recordFile}.new`, recordFile);
  both = next;
}

const seen = new Map(); // server: {mark, projects}
// The projects by folder, asked for anew only after a change. The mark is taken before asking: a
// change meanwhile is looked at in the next round.
async function projects(server) {
  const now = server.mark();
  const last = seen.get(server);
  if (last?.mark === now) return last.projects;
  const found = new Map((await server.list()).map((p) => [real(p.folder), p]));
  seen.set(server, { mark: now, projects: found });
  return found;
}

const later = new Map(); // folder: {at, wait}, after a failure

async function round() {
  const lists = new Map([[paseo, await projects(paseo)]]);
  lists.set(second, await projects(second));
  // After the lists: what is finished by now is in both.
  const making = busy();
  const next = new Set([...both].filter((f) => lists.get(paseo).has(f) || lists.get(second).has(f)));
  for (const f of lists.get(paseo).keys()) if (lists.get(second).has(f)) next.add(f);
  save(next);
  for (const [from, to] of [[paseo, second], [second, paseo]]) {
    for (const [folder, project] of lists.get(from)) {
      if (both.has(folder) || project.hidden || making.has(folder) || own(folder) || later.get(folder)?.at > Date.now()) continue;
      if (!fs.statSync(folder, { throwIfNoEntry: false })?.isDirectory()) continue;
      try {
        await to.add(project);
        later.delete(folder);
        save(new Set([...both, folder]));
      } catch (error) {
        const wait = Math.min((later.get(folder)?.wait ?? 5 * SECOND) * 2, LONGEST);
        later.set(folder, { at: Date.now() + wait, wait });
        console.error(`${folder} was not added to ${to.name}: ${error.message}`);
      }
    }
  }
}

exports.follow = async () => {
  let said;
  for (;;) {
    try {
      await round();
      said = undefined;
    } catch (error) {
      // A server that isn't up yet is no news.
      if (error.code !== "ECONNREFUSED" && error.message !== said) console.error(`the projects were not compared: ${error.message}`);
      said = error.message;
    }
    await new Promise((resolve) => setTimeout(resolve, EVERY));
  }
};
