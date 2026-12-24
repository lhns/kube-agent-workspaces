import assert from "node:assert/strict";
import { test } from "node:test";
import type { Workspace } from "../client/api.ts";
import { nextStep, accounts, costText, diskKey, dollars, emptyForm, folder, guard, newWorkspace, pollInterval, sizeText, signInScript, sizeValue, toggle, repositoryText, signInWarning, derivedName, onGitHub, unlisted, formName, isRecent, setUnsigned, unsigned } from "../client/model.ts";

const ws = (w: Partial<Workspace>): Workspace => ({
  name: "a",
  repository: null,
  profile: "default",
  storage: "10Gi",
  grants: [],
  powerState: "On",
  phase: "Running",
  message: "",
  serverID: "s",
  createdAt: "",
  ...w,
});

test("asks often only while something starts or stops", () => {
  assert.equal(pollInterval(undefined), 30000);
  assert.equal(pollInterval([ws({}), ws({ powerState: "Off", phase: "Off" }), ws({ phase: "Error" })]), 30000);
  for (const w of [{ phase: "Starting" }, { phase: "Stopping" }, { phase: "Off" }, { powerState: "Off" }] as const) {
    assert.equal(pollInterval([ws({}), ws(w)]), 5000, JSON.stringify(w));
  }
});

test("money", () => {
  assert.equal(costText({ spend: "1.5", budget: "20" }), "$1.50 of $20.00");
  assert.equal(dollars("0"), "$0.00");
  assert.equal(dollars("0.000001"), "less than $0.01");
});

test("sizes", () => {
  assert.equal(sizeText("10Gi"), "10 GB");
  assert.equal(sizeText("500Mi"), "500 MB");
  assert.equal(sizeText("12345"), "12345");
  assert.equal(sizeValue(" 20 "), "20Gi");
  assert.equal(sizeValue("1,5 GB"), "1.5Gi");
  assert.equal(sizeValue("500Mi"), "500Mi");
  assert.equal(sizeValue("much"), "much");
});

test("a new workspace leaves out what the server decides", () => {
  assert.deepEqual(newWorkspace({ ...emptyForm, name: " demo ", ref: "main" }), { name: "demo" });
  assert.deepEqual(
    newWorkspace({ name: "d", url: "https://h/r", ref: "dev", profile: "big", storage: "3", grants: ["x"] }),
    { name: "d", repository: { url: "https://h/r", ref: "dev" }, profile: "big", storage: "3Gi", grants: ["x"] },
  );
});

test("the folder to open", () => {
  assert.equal(folder(ws({})), "/workspace/a");
  assert.equal(folder(ws({ repository: { url: "https://github.com/o/Hello-World.git" } })), "/workspace/Hello-World");
  assert.equal(folder(ws({ repository: { url: "https://github.com/o/repo/" } })), "/workspace/repo");
});

test("grants toggle", () => {
  assert.deepEqual(toggle(["b"], "a", true), ["a", "b"]);
  assert.deepEqual(toggle(["a", "b"], "a", false), ["b"]);
});

test("a second press while busy does nothing", async () => {
  const run = guard();
  let count = 0;
  let release = () => {};
  const first = run(() => new Promise<void>((done) => ((count += 1), (release = done))));
  await run(async () => void (count += 1));
  release();
  await first;
  assert.equal(count, 1);
  await assert.rejects(run(async () => Promise.reject(new Error("x"))));
  await run(async () => void (count += 1));
  assert.equal(count, 2);
});

test("asks often while a disk is being deleted", () => {
  assert.equal(pollInterval([], true), 5000);
  assert.equal(pollInterval([], false), 30000);
});

test("a disk is one volume, not its name", () => {
  const disk = { name: "a", storage: "1Gi", createdAt: "2026-01-01T00:00:00Z" };
  assert.notEqual(diskKey(disk), diskKey({ ...disk, createdAt: "2026-01-02T00:00:00Z" }));
});

test("signing in runs the vendor's own command and keeps the terminal", () => {
  for (const account of accounts) {
    const script = signInScript(account);
    // Unchanged and unredirected: nothing of ours reads what it prints.
    assert.ok(script.split("\n").includes(account.command), script);
    assert.match(script, /while :; do sleep/);
  }
  assert.deepEqual(
    accounts.map((a) => a.command),
    ["claude auth login", "codex login --device-auth", "kaw-github-login"],
  );
});

test("GitHub says what an agent gets with it", () => {
  const [claude, , github] = accounts;
  assert.equal(signInWarning(github, "a"), "An agent in a can then read and change every repository this sign-in covers.");
  assert.match(signInWarning(claude, "a"), /used only in a/);
  // A clone can fail after a sign-in that worked.
  assert.doesNotMatch(signInScript(github), /Signing in to GitHub did not work/);
});

test("a repository is shown short", () => {
  assert.equal(repositoryText({ url: "https://h/o/r.git", ref: "dev" }), "h/o/r (dev)");
  assert.equal(repositoryText({ url: "https://h/o/r" }), "h/o/r");
});

test("what a new sandbox needs next", () => {
  assert.equal(nextStep(false, false), "Next: sign in, once it is running.");
  assert.equal(nextStep(true, true), "Next: sign in. OpenCode also works without signing in.");
});

test("a name from the repository", () => {
  const of = (path: string) => derivedName(`https://h/o/${path}`);
  assert.equal(of("online-shop.git"), "online-shop");
  assert.equal(of("My_Repo.js/"), "my-repo-js");
  assert.equal(of("42-answers"), "answers");
  assert.equal(of("a".repeat(24) + "-b"), "a".repeat(24));
  // The server says how long a name may be.
  assert.equal(derivedName("https://h/o/abcdef", 4), "abcd");
  assert.equal(formName({ ...emptyForm, url: "https://h/o/abc-def" }, 4), "abc");
  assert.equal(of("x-proxy-proxy"), "x");
  // Nothing to go by, or a name the server keeps for itself.
  for (const none of ["123", "---", "home-page"]) assert.equal(of(none), "", none);
  for (const none of ["", "https://h", "https://h/", "http://h/o/r", "online-shop"]) assert.equal(derivedName(none), "", none);
});

test("a typed name wins over the repository's", () => {
  assert.equal(formName({ ...emptyForm, url: "https://h/o/r" }), "r");
  assert.equal(formName({ ...emptyForm, url: "https://h/o/r", name: " mine " }), "mine");
  assert.equal(newWorkspace({ ...emptyForm, url: "https://h/o/r" }).name, "r");
});

test("a reload does not ask for a new sandbox again", () => {
  assert.equal(isRecent("1000", 1500), true);
  assert.equal(isRecent("1000", 60000), false);
  assert.equal(isRecent(undefined, 1000), false);
});

test("which new sandboxes nobody signed in to", () => {
  const kept = new Map<string, string>();
  const store = { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => void kept.set(k, v) };
  setUnsigned(store, "a", true);
  setUnsigned(store, "b", true);
  setUnsigned(store, "a", false);
  assert.deepEqual(unsigned(store), ["b"]);
  assert.deepEqual(unsigned(undefined), []);
  assert.deepEqual(unsigned({ ...store, getItem: () => "{" }), []);
});

test("only GitHub's repositories need the GitHub sign-in", () => {
  assert.equal(onGitHub("https://github.com/a/b"), true);
  for (const url of ["https://gitlab.com/a/b", "https://github.com.example.org/a/b", "https://example.org/github.com/b"]) assert.equal(onGitHub(url), false, url);
});

test("grants a sandbox holds that are no longer offered", () => {
  const offered = [{ name: "a", hosts: [] }];
  assert.deepEqual(unlisted(offered, ["a", "gone"]), ["gone"]);
  assert.deepEqual(unlisted(offered, ["a"]), []);
});
