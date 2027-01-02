// The helper as it runs in a sandbox (projects.js): its port, the script and when it ends.
// Run in the image, in a container with at most 384 MB and no swap (one script takes all it
// gets) and a small file system at /small.
"use strict";
const cp = require("child_process");
const crypto = require("crypto");
const fs = require("fs");
const net = require("net");

const helperFile = process.env.KAW_HELPER_JS || "/etc/kaw/projects.js";
const PORT = 3999;
const SECRET = "made-up-marker-8c1f"; // in every script: never in the helper's log
let home = "/tmp/serve-home";
const setupFile = "/tmp/serve-setup.json";
let env;
let helper;
let exited;
let log = "";
let failed = 0;
let checks = 0;

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));
const expect = (what, got, want) => {
  checks++;
  if (JSON.stringify(got) === JSON.stringify(want)) return;
  failed++;
  console.log(`FAIL: ${what}\n  got:  ${String(JSON.stringify(got)).slice(0, 400)}\n  want: ${JSON.stringify(want)}`);
};
const read = (file) => {
  try {
    return fs.readFileSync(`${home}/${file}`, "utf8");
  } catch {
    return undefined;
  }
};
async function until(what, test, seconds = 15) {
  for (const end = Date.now() + seconds * 1000; ; await sleep(100)) {
    const got = await test();
    if (got) return got;
    if (Date.now() > end) {
      expect(what, "not in time", "in time");
      return undefined;
    }
  }
}

function set(files, script) {
  const body = { files, script };
  const version = crypto.createHash("md5").update(JSON.stringify(body)).digest("hex");
  fs.writeFileSync(`${setupFile}.new`, JSON.stringify({ version, ...body }));
  fs.renameSync(`${setupFile}.new`, setupFile);
  return version;
}
const off = () => set({});
const script = (text) => set({}, `# ${SECRET}\n${text}\n`);

// Started once what it is to see is there: without anything to do it ends at once.
function start(extra = {}) {
  env = { ...process.env, HOME: home, KAW_SETUP_FILE: setupFile, KAW_PROJECTS_FILE: "/nonexistent", KAW_PROJECTS_PORT: String(PORT), KAW_PATH: `${home}/bin:${process.env.PATH}`, KAW_SETUP_LINGER: "3000", ...extra };
  helper = cp.spawn(process.execPath, [helperFile], { env, stdio: ["ignore", "pipe", "pipe"] });
  exited = new Promise((resolve) => helper.on("exit", resolve));
  helper.stdout.on("data", (data) => (log += data));
  helper.stderr.on("data", (data) => (log += data));
}
const alive = () => helper.exitCode === null && helper.signalCode === null;
async function stop() {
  if (alive()) helper.kill("SIGKILL");
  await exited;
}
async function fresh() {
  if (helper) await stop();
  fs.rmSync(home, { recursive: true, force: true });
  fs.rmSync(setupFile, { force: true });
  fs.mkdirSync(home, { recursive: true });
}

async function ask(method, path, body) {
  for (let tries = 0; ; tries++) {
    try {
      const res = await fetch(`http://127.0.0.1:${PORT}${path}`, { method, body: body && JSON.stringify(body) });
      const text = await res.text();
      let json;
      try {
        json = JSON.parse(text);
      } catch {}
      return { status: res.status, ...json };
    } catch (error) {
      if (tries > 30 || !alive()) return { status: 0 };
      await sleep(100);
    }
  }
}
const state = (name, seconds) =>
  until(`the script is ${name}`, async () => {
    const said = await ask("GET", "/setup");
    return said.script?.state === name && said;
  }, seconds);
// A process that is dead but not reaped yet doesn't count.
const procGroupAlive = (pid) =>
  fs.readdirSync("/proc").filter((d) => /^\d+$/.test(d)).some((d) => {
    try {
      const fields = fs.readFileSync(`/proc/${d}/stat`, "utf8").split(") ").pop().split(" ");
      return Number(fields[2]) === pid && fields[0] !== "Z";
    } catch {
      return false;
    }
  });
const rss = () => Number(/VmRSS:\s+(\d+)/.exec(fs.readFileSync(`/proc/${helper.pid}/status`, "utf8"))[1]) / 1024;

async function main() {
  // Nothing to do: it ends at once.
  await fresh();
  off();
  start();
  await exited;
  expect("without a setup it ends", helper.exitCode, 0);

  await fresh();
  const version = script(`
echo out; echo err >&2
{ echo "PATH=$PATH"; echo "KAW_PATH=\${KAW_PATH-unset}"; echo "HOME=$HOME"; echo "PWD=$PWD"; echo "nice=$(nice)"; } >env
cut -d' ' -f5 /proc/$$/stat >group; echo $$ >pid
if read -r line; then echo answered; else echo no-answer; fi >asked
( : </dev/tty ) 2>/dev/null && echo tty >>asked
echo run >>runs`);
  start();
  let said = await state("done");
  expect("its output", said?.script.output, "out\nerr\n");
  expect("since and seconds", [Number.isNaN(Date.parse(said?.script.since)), Number.isInteger(said?.script.seconds)], [false, true]);
  expect("the version and nothing kept", [said?.version, said?.kept, said?.full], [version, [], false]);
  expect("its environment", read("env"), `PATH=${env.KAW_PATH}\nKAW_PATH=unset\nHOME=${home}\nPWD=${home}\nnice=19\n`);
  expect("its own process group", read("group"), read("pid"));
  expect("it can't ask", read("asked"), "no-answer\n");
  expect("GET / stays the report of the projects", (await ask("GET", "/")).projects, []);
  expect("another method", (await ask("POST", "/")).status, 405);
  expect("run of another version", (await ask("POST", "/setup/run", { version: "0".repeat(32) })).status, 409);
  expect("replace of what isn't kept", (await ask("POST", "/setup/replace", { path: ".bashrc", seen: "" })).status, 409);
  expect("a body that isn't one", (await ask("POST", "/setup/run", "x")).status, 409);

  // The same text with other files: not again. Run again: again. A changed text: again.
  set({ note: { content: "n" } }, fs.readFileSync(`${home}/.kaw/setup/script.sh`, "utf8"));
  await until("the file arrives", () => read("note") === "n", 5);
  await sleep(1500);
  expect("saving a file doesn't run it", read("runs"), "run\n");
  const again = set({ note: { content: "m" } }, fs.readFileSync(`${home}/.kaw/setup/script.sh`, "utf8"));
  said = await ask("POST", "/setup/run", { version: again });
  expect("run again answers", [said.status, said.script?.state, read("note")], [200, "running", "m"]);
  await until("run again runs", () => read("runs") === "run\nrun\n");
  script("echo changed >>runs");
  await until("a changed script runs", () => read("runs") === "run\nrun\nchanged\n");

  // A request that is refused on a setup it was first to read doesn't lose it.
  for (const n of [1, 2, 3]) {
    set({ note: { content: `r${n}` } }, fs.readFileSync(`${home}/.kaw/setup/script.sh`, "utf8"));
    expect("refused run", (await ask("POST", "/setup/run", { version: "0".repeat(32) })).status, 409);
    await until("what a refused request read still arrives", () => read("note") === `r${n}`, 5);
  }

  script("echo no; exit 3");
  expect("failing", (await state("failed"))?.script.output, "no\n");
  script("kill -9 $$");
  await state("killed");

  // Hanging: switching off stops it and all it waits for.
  script("echo $$ >pid; echo begun; sleep 300; echo never");
  said = await state("running");
  await until("its output while it runs", async () => (await ask("GET", "/setup")).script?.output === "begun\n");
  let pid = Number(read("pid"));
  await sleep(2100);
  expect("it counts", (await ask("GET", "/setup")).script.seconds >= 2, true);
  script("echo $$ >pid; sleep 300");
  await until("a changed script stops the running one", () => !procGroupAlive(pid));
  await until("the next one is there", () => Number(read("pid")) !== pid);
  pid = Number(read("pid"));
  const last = off();
  await until("switching off stops it", () => !procGroupAlive(pid));
  // Nothing is left, and the page still wants to hear that it arrived.
  expect("it says that the last change arrived", (await ask("GET", "/setup")).version, last);
  await exited;
  expect("and with nothing left it ends", helper.exitCode, 0);

  // Leaves something running: the script has ended, and that one goes on and can still write.
  await fresh();
  script("echo hi; (sleep 2; echo late; echo ok >later) & ");
  start();
  expect("something left running", (await state("done"))?.script.output, "hi\n");
  await until("what it left goes on", () => read("later") === "ok\n");

  // 50 MB of output, and a script of 200 KB.
  await fresh();
  script("head -c 50000000 /dev/zero | tr '\\0' x; echo; echo end");
  start();
  said = await state("done", 60);
  expect("50 MB: the end of it", [said?.script.output.length <= 16384, said?.script.output.slice(-6)], [true, "x\nend\n"]);
  expect("50 MB: bounded on disk", fs.statSync(`${home}/.kaw/setup/record.json`).size < 40000, true);
  console.log(`helper after 50 MB of output: ${rss().toFixed(0)} MB`);
  script("head -c 40000 /dev/urandom");
  said = await state("done");
  expect("bytes that aren't text stay bounded", Buffer.byteLength(said?.script.output ?? "x".repeat(20000)) <= 16384, true);
  script(`${"# a long line of a long script\n".repeat(7000)}echo long`);
  expect("200 KB of script", (await state("done"))?.script.output, "long\n");

  // Out of memory: the script is lost, the helper isn't. Only under a small limit, so that a run
  // elsewhere doesn't take the machine's memory; and never more than that. KAW_TEST_OOM=0 leaves
  // it out, for a Docker daemon that doesn't stand it.
  const limit = Number(fs.readFileSync("/sys/fs/cgroup/memory.max", "utf8")) / 2 ** 20;
  if (process.env.KAW_TEST_OOM !== "0") {
    expect("a limit small enough to try the lack of memory", limit <= 384, true);
  }
  if (process.env.KAW_TEST_OOM !== "0" && limit <= 384) {
    script(`echo 1000 >/proc/self/oom_score_adj
exec ${process.execPath} -e 'const a = []; for (let mb = 0; mb < ${Math.ceil(limit) + 32}; mb += 8) a.push(Buffer.alloc(8 << 20, 1))'`);
    await state("killed", 60);
  }

  // A setup of 200 files while idle.
  await fresh();
  set(Object.fromEntries(Array.from({ length: 200 }, (_, i) => [`.many/${i}`, { content: "x".repeat(4000) }])));
  start();
  await until("200 files", () => read(".many/199"), 5);
  await sleep(3000);
  console.log(`helper with 200 files (800 KB): ${rss().toFixed(0)} MB`);

  // The sandbox restarted while it ran: not begun again by itself.
  await fresh();
  script("echo $$ >pid; echo x >>runs; sleep 300");
  start();
  await state("running");
  await until("it has begun", () => read("runs"));
  await stop();
  process.kill(-Number(read("pid")), "SIGKILL");
  start();
  said = await state("interrupted");
  await sleep(2000);
  expect("interrupted isn't begun again", read("runs"), "x\n");
  const now = JSON.parse(fs.readFileSync(setupFile)).version;
  expect("run again after it", (await ask("POST", "/setup/run", { version: now })).script?.state, "running");
  await until("it runs", () => read("runs") === "x\nx\n");
  process.kill(-Number(read("pid")), "SIGKILL");

  // Before setup.json is there nothing is done.
  await fresh();
  start({ KAW_SETUP_FILE: `${setupFile}.later` });
  await exited;
  expect("without setup.json it ends", helper.exitCode, 0);

  // The proxy isn't there yet when the sandbox starts: the script waits for it.
  const port = PORT + 1;
  await fresh();
  script('echo "$HTTPS_PROXY" >runs');
  start({ HTTPS_PROXY: `http://127.0.0.1:${port}` });
  await state("running");
  await sleep(2000);
  expect("it waits for the proxy", read("runs"), undefined);
  const proxy = net.createServer((socket) => socket.destroy()).listen(port, "127.0.0.1");
  await state("done");
  expect("and has its variables", read("runs"), `http://127.0.0.1:${port}\n`);
  proxy.close();
  // A restart while it waited: it hasn't run, so it runs.
  script("echo y >>runs2");
  await state("running");
  await stop();
  start({ HTTPS_PROXY: "" });
  await state("done");
  expect("a run that was only waiting", read("runs2"), "y\n");

  // A file that stays keeps it there, also when switched off.
  await fresh();
  fs.writeFileSync(`${home}/own`, "mine");
  set({ own: { content: "yours" }, other: { content: "o" } });
  start();
  said = await until("the file is kept", async () => {
    const got = await ask("GET", "/setup");
    return got.kept?.length && got;
  });
  expect("kept", said?.kept.map((k) => [k.path, k.why, /^[0-9a-f]{32}$/.test(k.seen)]), [["own", "there", true]]);
  fs.writeFileSync(`${home}/other`, "changed");
  off();
  await until("kept while off", async () => (await ask("GET", "/setup")).kept?.[0]?.path === "other");
  await sleep(1500);
  expect("it stays for what is still there", alive(), true);
  said = await ask("GET", "/setup");
  expect("remove", (await ask("POST", "/setup/replace", { path: "other", seen: said.kept[0].seen })).kept, []);
  await exited;
  expect("then it ends", [helper.exitCode, read("other"), read("own")], [0, undefined, "mine"]);

  // A full disk: nothing is begun without a note of it, and it is once there is room.
  home = "/small";
  for (const name of fs.readdirSync(home)) fs.rmSync(`${home}/${name}`, { recursive: true, force: true });
  await stop();
  off();
  start();
  await exited;
  cp.spawnSync("dd", ["if=/dev/zero", "of=/small/fill", "bs=1k"]);
  set({ f: { content: "f".repeat(5000) } }, `echo ${SECRET} >/tmp/serve-ran`);
  fs.rmSync("/tmp/serve-ran", { force: true });
  start();
  said = await until("full is said", async () => {
    const got = await ask("GET", "/setup");
    return got.full && got;
  });
  expect("full: no script", [said?.script, fs.existsSync("/tmp/serve-ran")], [undefined, false]);
  fs.rmSync("/small/fill");
  await until("with room again the script runs", () => fs.existsSync("/tmp/serve-ran"), 25);
  await stop();

  expect("the log has nothing of the setup", log.includes(SECRET) || log.includes("/dev/zero"), false);
  console.log(`${checks} checks`);
  process.exit(failed ? 1 : 0);
}
main().catch((error) => {
  console.log("FAIL:", error);
  process.exit(1);
});
