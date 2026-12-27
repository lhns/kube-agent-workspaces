// Type errors in our own files and in those of upstream's that we change: the build strips types
// without looking at them. Run in the build stage, on the checkout apply.mjs has changed.
// Upstream's other files are upstream's business, and checking them all takes far longer.
import { execFileSync, spawnSync } from "node:child_process";
import { readdirSync, writeFileSync } from "node:fs";
import { relative } from "node:path";

const web = "/src/apps/web";
const changed = execFileSync("git", ["-C", "/src", "status", "--porcelain", "--untracked-files=all"], { encoding: "utf8" })
  .split("\n")
  .map((line) => line.slice(3))
  .filter((file) => /^(apps\/web|packages\/[^/]+)\/src\/.*\.tsx?$/.test(file))
  .map((file) => relative(web, `/src/${file}`));
if (!changed.some((file) => file.startsWith("src/kaw/"))) throw new Error("our files aren't there");

writeFileSync(
  `${web}/tsconfig.kaw.json`,
  JSON.stringify({ extends: "./tsconfig.json", compilerOptions: { types: ["vite/client"] }, include: ["src/vite-env.d.ts", ...changed] }),
);
const pnpm = "/src/node_modules/.pnpm";
const typescript = readdirSync(pnpm).find((name) => name.startsWith("typescript@"));
const tsc = spawnSync(
  process.execPath,
  ["--max-old-space-size=6000", `${pnpm}/${typescript}/node_modules/typescript/bin/tsc`, "-p", "tsconfig.kaw.json", "--noEmit", "--pretty", "false"],
  { cwd: web, encoding: "utf8", maxBuffer: 1 << 26 },
);
const said = `${tsc.stdout}${tsc.stderr}`;
// Ran out of memory, or didn't run at all.
if (tsc.status !== 0 && !said.includes("error TS")) throw new Error(`the check didn't finish:\n${said.slice(-2000)}`);
const ours = said.split("\n").filter((line) => changed.some((file) => line.startsWith(`${file}(`)));
if (ours.length) {
  console.error(ours.join("\n"));
  process.exit(1);
}
console.log(`no type errors in ${changed.length} files`);
