import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { accounts, allowedLink, asksAgain, lineCount, pastedCode, readSignIn, remember, signInScript, signInTerminals, signInWarning, size, started, succeeded } from "./signin.ts";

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
    const run = script.replace(/^timeout .*$/m, "false").replace(/^.* >\/dev\/null 2>&1$/m, "true").replace("sleep 3600", "");
    assert.match(execFileSync("sh", ["-c", run], { encoding: "utf8" }), /^\[sign-in exit=1 status=0\]$/m);
  }
});

test("the warning before signing in", () => {
  assert.equal(signInWarning(github, "a", true), "An agent in a can then read and change every repository this sign-in covers.");
  assert.equal(signInWarning(claude, "a", false), "Your Claude login is stored in a. Agents in it could read it.");
  assert.match(signInWarning(claude, "a", true), /could read it\. A subscription isn't counted under model costs\.$/);
});

test("signed in from before is not a success", () => {
  const read = (exit: number, status: number, ...lines: string[]) => [...lines, `[sign-in exit=${exit} status=${status}]`];
  const worked = (account: (typeof accounts)[number], lines: string[]) => succeeded(readSignIn(lines, account), account);
  assert.equal(worked(claude, read(0, 0)), true);
  // A wrong code, with a login from before.
  assert.equal(worked(claude, read(1, 0)), false);
  assert.equal(worked(codex, read(124, 0)), false);
  assert.equal(worked(claude, read(0, 1)), false);
  // GitHub signed in, then the clone failed.
  assert.equal(worked(github, read(1, 0, "Cloning https://github.com/o/r")), true);
  assert.equal(worked(github, read(1, 0)), false);
  assert.equal(worked(claude, read(1, 0, "Cloning x")), false);
  assert.equal(succeeded(readSignIn([], claude), claude), false);
});

test("another terminal of the name is left over, not taken up", () => {
  const entries = [
    { id: "planted", name: "paseo-sign-in-claude" },
    { id: "mine", name: "paseo-sign-in-claude" },
    { id: "codex", name: "paseo-sign-in-codex" },
    { id: "shell", name: "Terminal" },
  ];
  assert.deepEqual(signInTerminals(entries, claude, { workspaceId: "w", id: "mine" }), { found: "mine", leftover: ["planted"] });
  assert.equal(signInTerminals(entries, claude, { workspaceId: "w", id: "gone" }).found, undefined);
  assert.equal(signInTerminals(entries, claude, { workspaceId: "w", id: "codex" }).found, undefined);
  assert.deepEqual(signInTerminals(entries, claude, undefined).leftover, ["planted", "mine"]);
});

test("only the terminal this browser started is remembered, by its ids alone", () => {
  const kept = new Map<string, string>();
  const store = { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => void kept.set(k, v) };
  assert.equal(started(store, "s", claude), undefined);
  remember(store, "s", claude, { workspaceId: "w", id: "t", link: "secret" } as { workspaceId: string; id: string });
  assert.deepEqual(started(store, "s", claude), { workspaceId: "w", id: "t" });
  assert.equal(started(store, "s", codex), undefined);
  assert.equal(started(store, "other", claude), undefined);
  assert.doesNotMatch([...kept.values()].join(), /secret/);
  remember(store, "s", claude, undefined);
  assert.equal(started(store, "s", claude), undefined);
  assert.equal(started(undefined, "s", claude), undefined);
});
