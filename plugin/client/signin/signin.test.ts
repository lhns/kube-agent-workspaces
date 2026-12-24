import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { accounts, allowedLink, asksAgain, lineCount, pastedCode, readSignIn, signInScript, signInWarning, size } from "./signin.ts";

const [claude, codex, github] = accounts;

// What the real commands of the workspace image print (fixtures/), as Paseo's capture gives it:
// the terminal's lines without escape sequences.
function captured(name: string): string[] {
  const raw = readFileSync(`${import.meta.dirname}/fixtures/${name}.txt`, "utf8");
  // eslint-disable-next-line no-control-regex
  return raw.replace(/\x1b\][^\x07\x1b]*(\x07|\x1b\\)|\x1b\[[0-9;?]*[A-Za-z]|\x1b\\/g, "").split(/\r?\n/).map((line) => line.replace(/\r/g, "").trimEnd());
}

test("the real output of each command", () => {
  const read = readSignIn(captured("claude-prompt").slice(0, 4), claude);
  assert.match(read.link!, /^https:\/\/claude\.ai\/oauth\/authorize\?/);
  assert.equal(read.code, undefined);
  assert.deepEqual(readSignIn(captured("codex-prompt"), codex), { link: "https://auth.openai.com/codex/device", code: "ABCD-12345", cloning: false });
  assert.deepEqual(readSignIn(captured("github-prompt"), github), { link: "https://github.com/login/device", code: "ABCD-1234", cloning: false });
});

test("a code Claude finds incomplete is asked for again, a wrong one ends the command", () => {
  const before = lineCount(captured("claude-wrong-code").slice(0, 4));
  assert.equal(before, 4);
  const incomplete = captured("claude-wrong-code").slice(0, 6);
  assert.equal(asksAgain(incomplete, before), true);
  const wrong = captured("claude-wrong-code-state");
  assert.equal(asksAgain(wrong, before), false);
  assert.equal(asksAgain(captured("claude-prompt").slice(0, 4), before), false);
});

test("only the vendor's own link is shown", () => {
  assert.ok(allowedLink("https://claude.com/cai/oauth/authorize?a=1", claude));
  for (const bad of [
    "https://claude.ai.evil.com/oauth/authorize",
    "https://claude.ai@evil.com/oauth/authorize",
    "https://evil.com@claude.ai/oauth/authorize",
    "http://claude.ai/oauth/authorize",
    "https://claude.ai:8443/oauth/authorize",
    "https://claude.ai/oauth/other",
    "https://github.com/login/device",
    "not a link",
  ]) {
    assert.equal(allowedLink(bad, claude), undefined, bad);
  }
});

test("what can't be told is left out", () => {
  assert.deepEqual(readSignIn(["nothing here"], codex), { cloning: false });
  assert.equal(readSignIn(["AAAA-1111 BBBB-2222"], codex).code, undefined);
  const long = `https://claude.ai/oauth/authorize?${"a".repeat(size.cols)}`.slice(0, size.cols);
  assert.equal(readSignIn([long], claude).link, undefined);
});

test("how it ended", () => {
  assert.deepEqual(readSignIn(["Cloning https://github.com/o/r", "[sign-in exit=1 status=0]"], github), { cloning: true, end: { exit: 1, status: 0 } });
  assert.equal(readSignIn(["echo [sign-in exit=0 status=0] more"], claude).end, undefined);
});

test("only one line of visible characters is typed", () => {
  assert.equal(pastedCode("  abc#def \n"), "abc#def");
  for (const bad of ["", "a b", "a\nrm -rf /", "a\u0003", "x".repeat(2049)]) assert.equal(pastedCode(bad), undefined, JSON.stringify(bad));
});

test("the script runs the vendor's command unchanged and reports the end", () => {
  assert.deepEqual(
    accounts.map((a) => a.command),
    ["claude auth login", "codex login --device-auth", "kaw-github-login"],
  );
  for (const account of accounts) {
    const script = signInScript(account);
    assert.match(script, new RegExp(`^timeout --foreground \\d+ ${account.command}$`, "m"));
    // With stand-ins: the command fails, the status says signed in.
    const run = script.replace(/^timeout .*$/m, "false").replace(/^.* >\/dev\/null 2>&1$/m, "true").replace("sleep 120", "");
    assert.match(execFileSync("sh", ["-c", run], { encoding: "utf8" }), /^\[sign-in exit=1 status=0\]$/m);
  }
});

test("GitHub says what an agent gets with it", () => {
  assert.equal(signInWarning(github, "a"), "An agent in a can then read and change every repository this sign-in covers.");
  assert.match(signInWarning(claude, "a"), /used only in a/);
});
