import assert from "node:assert/strict";
import { test } from "node:test";
import type { Workspace } from "../client/api.ts";
import { cardMessage, hideHost, addNewProject, forgetNewProject, newProjects, newProjectsText, onNewProjects, pruneProjects, stayed, watchProjects, costText, diskKey, dollars, emptyForm, folder, guard, newWorkspace, pollInterval, sizeText, sizeValue, toggle, repositoryText, derivedName, onGitHub, unlisted, formName, isRecent, addDeleting, isDeleting, placeOf, pruneDeleting, setupText, waitsAt } from "../client/model.ts";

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

test("a repository is shown short", () => {
  assert.equal(repositoryText({ url: "https://h/o/r.git", ref: "dev" }), "h/o/r (dev)");
  assert.equal(repositoryText({ url: "https://h/o/r" }), "h/o/r");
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

test("which new projects are still to be opened", () => {
  const kept = new Map<string, string>();
  const store = { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => void kept.set(k, v) };
  addNewProject(store, ws({ name: "a", createdAt: "2026-01-01" }), 1000);
  addNewProject(store, ws({ name: "b", createdAt: "2026-01-01" }), 1000);
  forgetNewProject(store, "a");
  assert.deepEqual(newProjects(store), [{ name: "b", createdAt: "2026-01-01", seen: 1000 }]);
  assert.deepEqual(newProjects(undefined), []);
  assert.deepEqual(newProjects({ ...store, getItem: () => "{" }), []);
  assert.deepEqual(newProjects({ ...store, getItem: () => '["old"]' }), []);
});

test("a project that won't be opened is forgotten", () => {
  const kept = new Map<string, string>();
  const store = { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => void kept.set(k, v) };
  const asked = ws({ createdAt: "2026-02-02" });
  const left = (...list: Workspace[]) => {
    pruneProjects(store, list);
    return newProjects(store).length;
  };
  const add = () => addNewProject(store, asked, 1000);
  add();
  // A list from before the creation: without it, or with an earlier sandbox of the name.
  assert.equal(left(), 1);
  assert.equal(left(ws({ createdAt: "2026-01-01", phase: "Error" })), 1);
  assert.equal(left(asked), 1);
  // Listed, then gone: deleted, maybe elsewhere.
  assert.equal(left(), 0);
  for (const change of [{ phase: "Error" }, { powerState: "Off" }, { createdAt: "2026-03-03" }] as const) {
    add();
    assert.equal(left({ ...asked, ...change }), 0, JSON.stringify(change));
  }
});

test("the user is waited for while they stay", () => {
  const kept = new Map<string, string>();
  const store = { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => void kept.set(k, v) };
  const waits = (now: number) => stayed(newProjects(store)[0]!, now);
  addNewProject(store, ws({}), 1000);
  const screen = { screenId: "workspaces" } as const;
  watchProjects(store, screen, 61000);
  assert.equal(waits(61000), true);
  // Left once: coming back to the screen does not undo it.
  watchProjects(store, null, 62000);
  watchProjects(store, screen, 63000);
  assert.equal(waits(63000), false);
  // The page was closed for a while.
  addNewProject(store, ws({}), 1000);
  watchProjects(store, screen, 200000);
  assert.equal(waits(200000), false);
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

test("the screen hears when a new project is done with", () => {
  const kept = new Map<string, string>();
  const store = { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => void kept.set(k, v) };
  addNewProject(store, { name: "notes", createdAt: "2026-01-01T00:00:00Z" } as never, 1);
  const seen: string[] = [];
  const stop = onNewProjects(() => seen.push(newProjectsText(store)));
  forgetNewProject(store, "notes");
  stop();
  forgetNewProject(store, "notes");
  assert.deepEqual(seen, ["[]"]);
});

test("the card leaves out only what it words itself", () => {
  const oom = "The sandbox ran out of memory and restarted on 24 Dec at 21:14 UTC.";
  const notCloned = "the repository was not cloned at the last start: for a private one, run kaw-github-login";
  assert.equal(cardMessage(oom), oom);
  assert.equal(cardMessage(notCloned), "");
  assert.equal(cardMessage(`${oom} Also: ${notCloned}`), oom);
});

test("which of the plugin's screens the address is", () => {
  const at = (path: string, search = "") => placeOf(`/h/home/plugin/kube-agent-workspaces/surface/${path}`, search);
  assert.deepEqual(at("workspaces", "?param.new=1"), { screenId: "workspaces" });
  assert.deepEqual(at("project", "?param.name=notes"), { screenId: "project", name: "notes" });
  assert.equal(placeOf("/h/x/workspace/1", ""), null);
  assert.equal(placeOf("/h/x/plugin/other/surface/workspaces", ""), null);
});

test("a project's own page waits for that project only", () => {
  const kept = new Map<string, string>();
  const store = { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => void kept.set(k, v) };
  addNewProject(store, ws({ name: "a" }), 1000);
  addNewProject(store, ws({ name: "b" }), 1000);
  const page = { screenId: "project", name: "a" } as const;
  const waiting = (now: number) => newProjects(store).map((p) => waitsAt(page, p, now));
  watchProjects(store, page, 2000);
  assert.deepEqual(waiting(2000), [true, false]);
  // Away, then back on its page: waited for again, also much later.
  watchProjects(store, null, 3000);
  watchProjects(store, page, 500000);
  assert.deepEqual(waiting(500000), [true, false]);
  assert.equal(waitsAt(null, newProjects(store)[0]!, 500000), false);
});

test("what happens while a project is set up", () => {
  const repository = { url: "https://h/o/r" };
  assert.equal(setupText(undefined), "Starting the sandbox…");
  assert.equal(setupText(ws({ phase: "Starting" })), "Starting the sandbox…");
  assert.equal(setupText(ws({ phase: "Off", repository })), "Starting the sandbox and copying your code…");
  assert.equal(setupText(ws({ phase: "Running", repository })), "Opening the project…");
});

test("a deleted sandbox is remembered until it is gone", () => {
  const kept = new Map<string, string>();
  const store = { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => void kept.set(k, v) };
  const old = ws({ name: "a", createdAt: "2026-01-01" });
  addDeleting(store, old);
  assert.equal(isDeleting(store, old), true);
  // Another sandbox of the name is not it.
  assert.equal(isDeleting(store, ws({ name: "a", createdAt: "2026-02-02" })), false);
  pruneDeleting(store, [old]);
  assert.equal(isDeleting(store, old), true);
  pruneDeleting(store, []);
  assert.equal(isDeleting(store, old), false);
});

test("a sandbox being deleted is hidden until it is restored, or for a while", () => {
  const kept = new Map<string, string>();
  const store = { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => void kept.set(k, v) };
  const hidden = () => Object.keys(JSON.parse(kept.get("kaw-hidden-hosts") ?? "{}"));
  hideHost(store, "srv_a", true, 1000);
  hideHost(store, "srv_b", true, 2000);
  assert.deepEqual(hidden(), ["srv_a", "srv_b"]);
  hideHost(store, "srv_b", false, 3000);
  assert.deepEqual(hidden(), ["srv_a"]);
  hideHost(store, "srv_c", true, 400000);
  assert.deepEqual(hidden(), ["srv_c"]);
  for (const broken of ["{", "null"]) {
    kept.set("kaw-hidden-hosts", broken);
    hideHost(store, "srv_d", true, 1000);
    assert.deepEqual(hidden(), ["srv_d"]);
  }
});
