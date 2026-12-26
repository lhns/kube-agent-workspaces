// SPDX-License-Identifier: Apache-2.0
// The sign-in service (ADR 0032, docs/research/account-sign-in.md): runs the vendor's own command
// for a user, gives out its link, takes the code the user pastes, and hands the token to the
// controller's intake. For GitHub (ADR 0035) the command is gh's, which shows a code to type on
// GitHub's page. Protocol: internal/accounts/signin.go. Nothing the command prints is logged or
// answered but the link and that code.
"use strict";

const { execFile, spawn } = require("node:child_process");
const crypto = require("node:crypto");
const fs = require("node:fs");
const http = require("node:http");
const os = require("node:os");
const path = require("node:path");

const defaults = {
  command: "claude setup-token",
  gh: "gh", // of the image
  intake: "", // URL of the controller's intake
  token: "", // the chart's accountsToken, asked of the gateway and sent to the intake
  tmp: os.tmpdir(), // where each command's HOME is made: memory in the chart
  max: 10, // at once in all: five took 290 MB
  lifetime: 15 * 60000,
  checking: 60000, // for the answer to a code
  keep: 5 * 60000, // an ended sign-in can be asked about
  enterDelay: 150, // what arrives at once is a paste to Claude Code
  retryDelay: 1000,
  intakeTimeout: 30000,
  log: (entry) => console.log(JSON.stringify(entry)),
};

const maxOutput = 256 << 10;
const deviceLink = "https://github.com/login/device";
const deviceCode = /one-time code: ([A-Z0-9]{4}-[A-Z0-9]{4})(?![A-Za-z0-9-])/;
const expiring = "GitHub gave a sign-in that would end by itself, which isn't supported here. Paste a token instead.";
const linkHosts = ["claude.ai", "claude.com", "platform.claude.com"];

// The only place the user is sent. The browser checks it again.
function allowedLink(text) {
  let url;
  try {
    url = new URL(text);
  } catch {
    return undefined;
  }
  const ok = url.protocol === "https:" && !url.username && !url.password && !url.port &&
    linkHosts.includes(url.hostname) && url.pathname.endsWith("/oauth/authorize");
  return ok ? url.href : undefined;
}

// The newest link, taken only from a hyperlink (OSC 8), which holds it whole.
function findLink(output) {
  const links = [...output.matchAll(/\x1b\]8;[^;\x07\x1b]*;([^\x07\x1b]+)(?:\x07|\x1b\\)/g)];
  return links.map((m) => allowedLink(m[1])).filter(Boolean).pop();
}

// The token, by its form: success was never seen. It counts once another character follows it,
// or the command has ended, for a read can stop in its middle. What was typed is echoed, and is
// not a token.
function findToken(output, ended, typed = []) {
  // Colours may be anywhere; a cursor move parts two words.
  const text = output
    .replace(/\x1b\[[0-9;]*m/g, "")
    .replace(/\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b\[[0-9;?]*[A-Za-z]/g, " ");
  for (const m of text.matchAll(/sk-ant-oat[A-Za-z0-9_-]{20,}/g)) {
    const followed = m.index + m[0].length < text.length;
    if ((followed || ended) && !typed.some((t) => t.includes(m[0]))) return m[0];
  }
  return undefined;
}

// What the command says about a code. Words are placed by cursor moves, so spaces don't count.
function refusal(output) {
  const text = output.replace(/\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b\[[0-9;?]*[A-Za-z]|\s/g, "");
  if (text.includes("PressEntertoretry")) return "retry";
  if (text.includes("looklikethefullcode")) return "incomplete";
  return undefined;
}

// What each provider's sign-in runs, and how its token is found.
const providers = {
  claude: {
    // In a terminal, which script gives it; its output holds link and token.
    run: (o) => ["script", ["-qfec", `stty cols 1000 rows 50; exec ${o.command}`, "/dev/null"]],
    env: { TERM: "xterm-256color" },
    stdio: ["pipe", "pipe", "ignore"],
    read(session) {
      session.readClaude();
    },
    exited(session) {
      const token = findToken(session.output, true, session.typed);
      if (token) session.store(token);
      else session.fail(failed);
    },
  },
  github: {
    // Without a terminal and with its input closed gh asks nothing; it prints the code on stderr.
    run: (o) => [o.gh, ["auth", "login", "--hostname", "github.com", "--git-protocol", "https", "--web", "--no-expiring"]],
    env: { GH_TELEMETRY: "false", GH_NO_UPDATE_NOTIFIER: "1", GH_PROMPT_DISABLED: "1" },
    stdio: ["ignore", "pipe", "pipe"],
    read(session) {
      const found = session.state === "starting" && deviceCode.exec(session.output);
      if (found) {
        session.userCode = found[1];
        session.ask(deviceLink);
      }
    },
    // The token stays in gh's own files until HOME goes, with this process's end.
    async exited(session, code) {
      if (code !== 0) return session.fail(failed);
      const { home, o } = session;
      let hosts = "";
      try {
        hosts = fs.readFileSync(path.join(home, ".config", "gh", "hosts.yml"), "utf8");
      } catch {} // then gh can't answer either
      // Nothing here renews a token (ADR 0035).
      if (/refresh_token|expir/i.test(hosts)) return session.fail(expiring);
      const token = await new Promise((resolve) => {
        execFile(o.gh, ["auth", "token", "--hostname", "github.com"],
          { env: { ...session.env }, cwd: home, timeout: 10000 },
          (error, stdout) => resolve(error ? "" : stdout.trim()));
      });
      if (/^gho_[A-Za-z0-9_]+$/.test(token) && !session.ended) session.store(token);
      else session.fail(failed);
    },
  },
};

const validCode = (code) => typeof code === "string" && /^[\x21-\x7e]{1,2048}$/.test(code);

// script gives its command a session of its own, so its group alone is not all of it.
function killTree(pid) {
  const parents = new Map();
  for (const name of fs.readdirSync("/proc")) {
    if (!/^\d+$/.test(name)) continue;
    try {
      const stat = fs.readFileSync(`/proc/${name}/stat`, "utf8");
      parents.set(Number(name), Number(stat.slice(stat.lastIndexOf(")") + 2).split(" ")[1]));
    } catch {} // gone meanwhile
  }
  const tree = [pid];
  for (const at of tree) for (const [child, parent] of parents) if (parent === at) tree.push(child);
  for (const p of tree) for (const target of [-p, p]) {
    try {
      process.kill(target, "SIGKILL");
    } catch {} // no such group or process
  }
}

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const sentence = (s) => s.charAt(0).toUpperCase() + s.slice(1) + (/[.!?]$/.test(s) ? "" : ".");
const failed = "Signing in didn't work. Try again.";
const mayBeAdded = "Check your accounts: it may have been added.";

// One sign-in: one run of the command, and storing what it made.
class SignIn {
  constructor(options, request, forget) {
    this.o = options;
    this.request = request; // {user, provider, label | account}
    this.id = crypto.randomBytes(16).toString("hex");
    this.state = "starting";
    this.typed = [];
    this.output = "";
    this.dropped = 0; // characters cut off the front of output
    this.from = 0; // where the answer to what was last typed begins
    this.forget = forget;
    this.start();
  }

  get provider() {
    return providers[this.request.provider];
  }

  get ended() {
    return this.state === "done" || this.state === "failed";
  }

  view() {
    const { id, state, link, userCode, codeRefused, account, message } = this;
    const waiting = state === "waiting" && userCode ? { userCode } : {};
    return { id, state, ...(!this.ended && link ? { link } : {}), ...waiting, codeRefused, account, message };
  }

  say(state, more = {}) {
    this.state = state;
    this.o.log({ msg: "sign-in", id: this.id, state, ...more });
  }

  start() {
    this.home = fs.mkdtempSync(path.join(this.o.tmp, "sign-in-"));
    this.gone = new Promise((resolve) => {
      // Its own process group and, of the service's environment, nothing but the PATH.
      this.env = { PATH: process.env.PATH, HOME: this.home, LANG: "C.UTF-8", DISABLE_UPDATES: "1", ...this.provider.env };
      this.child = spawn(...this.provider.run(this.o), { detached: true, cwd: this.home, env: this.env, stdio: this.provider.stdio });
      const closed = async (code) => {
        await this.exited(code);
        fs.rmSync(this.home, { recursive: true, force: true });
        resolve();
      };
      this.child.on("error", () => closed("not started"));
      this.child.on("close", (code, signal) => closed(code ?? signal));
    });
    this.child.stdin?.on("error", () => {}); // it ended while being typed to
    for (const out of [this.child.stdout, this.child.stderr]) {
      out?.setEncoding("utf8");
      out?.on("data", (text) => this.read(text));
    }
    this.lifetime = setTimeout(() => this.fail("Signing in took too long. Start again."), this.o.lifetime);
    this.say("starting");
  }

  async exited(code) {
    this.o.log({ msg: "command ended", id: this.id, exit: code });
    if (this.ended || this.storing) return;
    await this.provider.exited(this, code);
  }

  read(text) {
    if (this.ended || this.storing) return;
    this.output += text;
    const over = this.output.length - maxOutput;
    if (over > 0) {
      this.output = this.output.slice(over);
      this.dropped += over;
    }
    this.provider.read(this);
  }

  readClaude() {
    const token = findToken(this.output, false, this.typed);
    if (token) return this.store(token);
    const answer = this.output.slice(Math.max(0, this.from - this.dropped));
    if (this.state === "checking" && !this.retrying) {
      const refused = refusal(answer);
      if (refused === "retry") {
        // The command then shows a new link and asks again.
        this.retrying = true;
        this.from = this.dropped + this.output.length;
        this.type("\r");
      } else if (refused) {
        this.ask(this.link);
      }
      return;
    }
    if (this.state === "starting" || this.retrying) {
      const link = findLink(answer);
      if (link) this.ask(link);
    }
  }

  // Waits for a code, the first or another one.
  ask(link) {
    clearTimeout(this.checking);
    this.codeRefused = this.state === "checking" || undefined;
    this.retrying = false;
    this.link = link;
    this.say("waiting", { codeRefused: this.codeRefused });
  }

  type(text) {
    this.child.stdin.write(text);
  }

  code(code) {
    if (this.state !== "waiting") return;
    this.typed.push(code);
    this.codeRefused = undefined;
    this.from = this.dropped + this.output.length;
    this.say("checking");
    this.type(code);
    this.enter = setTimeout(() => this.type("\r"), this.o.enterDelay);
    this.checking = setTimeout(() => this.fail("Checking the code took too long. Start again."), this.o.checking);
  }

  stop() {
    clearTimeout(this.lifetime);
    clearTimeout(this.checking);
    clearTimeout(this.enter);
    if (this.child.exitCode === null && this.child.signalCode === null && this.child.pid) killTree(this.child.pid);
  }

  finish(state, more) {
    this.stop();
    this.codeRefused = undefined;
    Object.assign(this, more);
    this.output = "";
    this.typed = [];
    this.say(state);
    setTimeout(this.forget, this.o.keep).unref();
  }

  fail(message) {
    if (!this.ended && !this.storing) this.finish("failed", { message });
  }

  // Ends it, unless there is a token: that is stored first.
  async end() {
    this.fail("Signing in was cancelled.");
    await this.storing;
    await this.gone;
  }

  store(token) {
    this.state = "checking";
    this.codeRefused = undefined;
    // Before the command is stopped, so that its end is not a failure.
    this.storing = this.hand(token).then((result) => this.finish(result.message ? "failed" : "done", result));
    this.stop();
  }

  // Gives the token to the intake; {account} or {message}. A new account is asked for again
  // only where it was surely not made.
  async hand(token) {
    const { user, provider, label, account } = this.request;
    const again = account !== undefined;
    // A GitHub account is named after its login, and the settings say how it was added.
    const signedIn = provider === "github" ? { signedIn: true } : {};
    const [url, body] = again
      ? ["/v1/accounts/key", { user, account, key: token, ...signedIn }]
      : ["/v1/accounts", { user, provider, label, key: token, ...signedIn }];
    let message;
    for (let attempt = 0; attempt < 4; attempt++) {
      if (attempt) await sleep(this.o.retryDelay);
      let status;
      let answer;
      try {
        const res = await fetch(this.o.intake + url, {
          method: "POST",
          headers: { Authorization: `Bearer ${this.o.token}`, "Content-Type": "application/json" },
          body: JSON.stringify(body),
          redirect: "manual",
          signal: AbortSignal.timeout(this.o.intakeTimeout),
        });
        status = res.status;
        answer = await res.json().catch(() => undefined); // the status says enough
      } catch (e) {
        // Only the reason: the request holds the token.
        const code = e.cause?.code ?? e.name;
        this.o.log({ msg: "intake not reached", id: this.id, error: code });
        message = "It couldn't be saved. Try again in a moment.";
        if (again || code === "ECONNREFUSED") continue;
        return { message: mayBeAdded };
      }
      if (status === 200 || status === 201) {
        const made = again ? account : answer?.id;
        return made ? { account: made } : { message: mayBeAdded };
      }
      this.o.log({ msg: "intake refused", id: this.id, status });
      // 401 is a wrong token: the administrator's to fix.
      message = status !== 401 && typeof answer?.message === "string" ? sentence(answer.message) : failed;
      // GitHub signs in whoever the browser is signed in as.
      if (provider === "github" && !again && status === 409) message += " Switch to the other account on GitHub first.";
      if (status === 503 || (again && status >= 500)) continue;
      if (status >= 500) return { message: mayBeAdded };
      return { message };
    }
    return { message };
  }
}

class Refusal {
  constructor(status, code, message) {
    Object.assign(this, { status, code, message });
  }
}
const badRequest = new Refusal(400, "invalid", "bad request body");
const noSignIn = new Refusal(404, "not_found", "there is no such sign-in");

function serve(given) {
  const o = { ...defaults, ...given };
  const users = new Map(); // one sign-in per user

  async function start(body) {
    const { user, provider, label, account } = body;
    if (typeof user !== "string" || !user || !Object.hasOwn(providers, provider)) throw badRequest;
    const given = [label, account].filter((v) => v !== undefined);
    // A new GitHub account has no name to give.
    const unnamed = provider === "github" && label === undefined && account === undefined;
    if (!unnamed && (given.length !== 1 || typeof given[0] !== "string" || !given[0])) throw badRequest;
    if (provider === "github" && label !== undefined) throw badRequest;
    // Again after each wait: another start may have come.
    for (let old = users.get(user); old && !old.ended; old = users.get(user)) await old.end();
    if ([...users.values()].filter((s) => !s.ended).length >= o.max) {
      throw new Refusal(503, "unavailable", "too many people are signing in: try again in a few minutes");
    }
    const request = account === undefined ? { user, provider, ...(label ? { label } : {}) } : { user, provider, account };
    const session = new SignIn(o, request, () => users.get(user) === session && users.delete(user));
    users.set(user, session);
    return session;
  }

  function own({ user, id }) {
    const session = users.get(user);
    if (!session || session.id !== id) throw noSignIn;
    return session;
  }

  const routes = {
    "/v1/sign-in": start,
    "/v1/sign-in/state": own,
    "/v1/sign-in/code": (body) => {
      const session = own(body);
      // GitHub takes its code on its own page.
      if (session.request.provider !== "claude") throw badRequest;
      if (!validCode(body.code)) throw new Refusal(400, "invalid", "that is not a code: copy it again from the page");
      session.code(body.code);
      return session;
    },
    "/v1/sign-in/cancel": async (body) => {
      const session = own(body);
      await session.end();
      return session;
    },
  };

  const hash = (s) => crypto.createHash("sha256").update(s).digest();
  const allowed = (header = "") => o.token !== "" && crypto.timingSafeEqual(hash(header), hash(`Bearer ${o.token}`));

  async function read(req) {
    let text = "";
    req.setEncoding("utf8");
    for await (const chunk of req) {
      text += chunk;
      if (text.length > 16 << 10) throw badRequest;
    }
    let body;
    try {
      body = JSON.parse(text);
    } catch {
      throw badRequest; // the parser's error quotes the body
    }
    if (typeof body !== "object" || body === null) throw badRequest;
    return body;
  }

  const server = http.createServer(async (req, res) => {
    let status = 200;
    let answer;
    try {
      if (!allowed(req.headers.authorization)) throw new Refusal(401, "forbidden", "not allowed");
      const route = req.method === "POST" && Object.hasOwn(routes, req.url) && routes[req.url];
      if (!route) throw new Refusal(404, "not_found", "there is nothing here");
      answer = (await route(await read(req))).view();
    } catch (e) {
      if (!(e instanceof Refusal)) o.log({ msg: "request failed", error: e.code ?? e.name });
      const r = e instanceof Refusal ? e : new Refusal(503, "unavailable", "try again in a moment");
      status = r.status;
      answer = { code: r.code, message: r.message };
    }
    res.writeHead(status, { "Content-Type": "application/json", "Cache-Control": "no-store" });
    res.end(JSON.stringify(answer));
  });
  // Waits for what is being stored, and ends the commands.
  server.end = () => Promise.all([...users.values()].map((s) => s.end()));
  return server;
}

module.exports = { allowedLink, findLink, findToken, refusal, validCode, serve };

if (require.main === module) {
  const { KAW_ACCOUNTS_TOKEN: token, KAW_INTAKE: intake } = process.env;
  if (!token || !intake) {
    console.error("KAW_ACCOUNTS_TOKEN and KAW_INTAKE must be set");
    process.exit(1);
  }
  // The command must not find them here.
  delete process.env.KAW_ACCOUNTS_TOKEN;
  const server = serve({ token, intake }).listen(8083);
  process.on("SIGTERM", () => {
    server.close();
    void server.end().then(() => process.exit(0));
  });
}
