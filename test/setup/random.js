// Random setups, changes in the sandbox and kills: what the sandbox wrote or deleted stays; what
// it left alone is as in the setup. node random.js [SEED [ROUNDS]]
"use strict";
const cp = require("child_process");
const fs = require("fs");
const p = require("path");

let x = Number(process.argv[2]) || 1;
const r = (n) => (x = (x * 48271) % 2147483647) % n;
const home = `/tmp/random-home-${x}`;
const setup = `${home}.json`;
const paths = ["a", "b/c", "b/d/e", "l", "f/g"];
const read = (file) => {
  try {
    const is = fs.lstatSync(file);
    return is.isSymbolicLink() ? `->${fs.readlinkSync(file)}` : is.isFile() ? fs.readFileSync(file, "utf8") : undefined;
  } catch {
    return undefined;
  }
};
const drive = (env) => cp.spawnSync("node", ["--require", p.join(__dirname, "crash.js"), p.join(__dirname, "drive.js")], { env, encoding: "utf8" });

let runs = 0;
let crashes = 0;
let wrong = 0;
for (let round = 0; round < (Number(process.argv[3]) || 60); round++) {
  fs.rmSync(home, { recursive: true, force: true });
  fs.mkdirSync(home);
  const own = {};
  const log = [];
  for (let step = 0; step < 7; step++) {
    const files = {};
    if (r(5)) for (const f of paths) if (r(3)) files[f] = f === "l" ? { link: r(2) ? "a" : "b" } : { content: `s${r(3)}` };
    const version = String(round * 10 + step).padStart(32, "0");
    fs.writeFileSync(setup, JSON.stringify({ version, files }));
    const env = { ...process.env, HOME: home, KAW_SETUP_FILE: setup };
    if (!r(2) && drive({ ...env, CRASH: String(1 + r(40)) }).signal) crashes++;
    const out = drive(env);
    runs++;
    log.push(JSON.stringify(files), (out.stdout + out.stderr).trim().slice(0, 300));
    for (const f of paths) {
      const now = read(p.join(home, f));
      const set = files[f] && (files[f].content ?? `->${files[f].link}`);
      const want = f in own ? own[f] : set;
      if (f in own && own[f] === undefined && set === undefined) delete own[f];
      if (now !== want && ++wrong < 4) console.log("WRONG", f, "is", now, "expected", want, log);
    }
    if (r(2)) {
      const f = paths[r(5)];
      const text = r(3) ? `own${r(99)}` : undefined;
      const file = p.join(home, f);
      const had = read(file);
      if (text === undefined) {
        if (had === undefined) continue;
        const noted = JSON.parse(read(`${home}/.kaw/setup/record.json`) || "{}").paths?.[f];
        fs.rmSync(file);
        // Without a note there is nothing that says it was ever there.
        if (noted) own[f] = undefined;
        else delete own[f];
      } else {
        fs.rmSync(file, { force: true });
        fs.mkdirSync(p.dirname(file), { recursive: true });
        fs.writeFileSync(file, text);
        own[f] = text;
      }
      log.push(`sandbox: ${f}=${text}`);
    }
  }
}
fs.rmSync(home, { recursive: true, force: true });
console.log(JSON.stringify({ runs, crashes, wrong }));
process.exit(wrong || !crashes ? 1 : 0);
