// Our name in the finished build, and the check that nothing of upstream's name or logos is left.
// Usage: node brand.mjs <copies> <dist>   (APP_NAME is read from the environment)
// <copies> holds upstream's assets/, public/ and t3WordmarkPath.ts as they were.
import { createHash } from "node:crypto";
import { readdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { tokenizer, tokTypes } from "acorn";

const [, , upstream, dist] = process.argv;
const name = process.env.APP_NAME;
// The one line that may name upstream (package/About.tsx).
const based = "Based on the T3 Code source code (MIT). Unofficial, not affiliated with T3 Tools, Inc.";

const files = (dir) =>
  readdirSync(dir, { withFileTypes: true, recursive: true })
    .filter((e) => e.isFile())
    .map((e) => join(e.parentPath, e.name));
const text = (file) => /\.(js|mjs|css|html|json|webmanifest|svg|txt)$/.test(file);

// Upstream's addresses lead nowhere, yet stay addresses: code builds on them.
// A feature of its own with no name of ours keeps the plain word; everywhere else its name becomes
// ours. "!T3-" is a marker the server writes and the app reads, never shown.
const renamed = [
  [/https?:\/\/(?:[a-z0-9-]+\.)*t3\.(?:codes|chat|tools|gg)\b[^"'`\s)<\\]*/gi, "https://example.invalid"],
  [/(?:[a-z0-9-]+\.)*t3\.codes/gi, "example.invalid"],
  [/\bT3(?:[ -]|%20)(?:Connect|Chat)\b/g, "Connect"],
  [/\bT3(?:[ -]|%20)Code\b/g, name],
  [/(?<![A-Za-z0-9_$!])T3(?![A-Za-z0-9_$])/g, name],
];
const forbidden = [/(?<![A-Za-z0-9_$!])T3(?![A-Za-z0-9_$])/, /t3\.codes/i];
const rename = (s) => renamed.reduce((out, [from, to]) => out.replace(from, to), s);

// In a script only what is in quotes may change: "T3" is also a name a minifier gives.
function strings(code, change) {
  let out = "";
  let from = 0;
  for (const token of tokenizer(code, { ecmaVersion: "latest", sourceType: "module" })) {
    if (token.type !== tokTypes.string && token.type !== tokTypes.template && token.type !== tokTypes.invalidTemplate) continue;
    out += code.slice(from, token.start) + change(code.slice(token.start, token.end));
    from = token.end;
  }
  return out + code.slice(from);
}

const sha = (file) => createHash("sha256").update(readFileSync(file)).digest("hex");
const theirs = new Set(
  [join(upstream, "assets"), join(upstream, "public")]
    .flatMap(files)
    .filter((f) => /\.(png|ico|svg|jpe?g|webp|icns)$/i.test(f))
    .map(sha),
);
// Upstream's wordmark, by the start of its path.
const wordmark = /T3_WORDMARK_PATH\s*=\s*"([^"]{24})/.exec(
  readFileSync(join(upstream, "t3WordmarkPath.ts"), "utf8"),
)?.[1];
if (!wordmark) throw new Error("the wordmark's path was not found: the check can't look for it");

const problems = [];
let kept = 0;
for (const file of files(dist)) {
  if (theirs.has(sha(file))) problems.push(`${file}: a picture of upstream's`);
  if (!text(file)) continue;
  const change = (quoted) => {
    const parts = quoted.split(based);
    kept += parts.length - 1;
    const changed = parts.map(rename);
    for (const part of changed) {
      for (const pattern of forbidden) {
        const at = part.search(pattern);
        if (at >= 0) problems.push(`${file}: ${JSON.stringify(part.slice(Math.max(at - 60, 0), at + 60))}`);
      }
    }
    return changed.join(based);
  };
  const before = readFileSync(file, "utf8");
  const after = /\.(js|mjs)$/.test(file) ? strings(before, change) : change(before);
  if (after.includes(wordmark)) problems.push(`${file}: upstream's wordmark`);
  writeFileSync(file, after);
}
if (kept !== 1) problems.push(`the line in About is there ${kept} times, not once`);

const manifest = join(dist, "manifest.webmanifest");
writeFileSync(
  manifest,
  JSON.stringify({ ...JSON.parse(readFileSync(manifest, "utf8")), name, short_name: name }, null, 2),
);

if (problems.length) {
  console.error(problems.slice(0, 40).join("\n"));
  process.exit(1);
}
console.log("no name or logo of upstream's is left");
