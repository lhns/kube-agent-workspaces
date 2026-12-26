import assert from "node:assert/strict";
import { test } from "node:test";
import type { Workspace } from "../client/api.ts";
import { addDeleting, costText, defaultOptions, deletionSoon, deletionText, keptFor, diskKey, dollars, guard, hideHost, isDeleting, keptNameText, missingRepository, newWorkspace, onGitHub, placeOf, plain, pollInterval, pruneDeleting, repositoryPath, repositoryText, sandboxName, sharedText, shownMessage, sizeText, sizeValue, startingMessage, toggle, unlisted, isOpen, lookText, serverOf, typedServer, menuSandboxes } from "../client/model.ts";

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

test("a new sandbox leaves out what the server decides", () => {
  assert.deepEqual(newWorkspace("demo", defaultOptions), { name: "demo" });
  assert.deepEqual(newWorkspace("d", { profile: "big", storage: "3", grants: ["x"] }), { name: "d", profile: "big", storage: "3Gi", grants: ["x"] });
});

test("a sandbox's own repository and the folder it is cloned into", () => {
  assert.equal(repositoryPath(ws({})), null);
  assert.equal(repositoryPath(ws({ repository: { url: "https://github.com/o/Hello-World.git" } })), "/workspace/Hello-World");
  assert.equal(repositoryPath(ws({ repository: { url: "https://github.com/o/repo/" } })), "/workspace/repo");
});

test("a repository is missing until Paseo knows it", () => {
  assert.equal(missingRepository(ws({ repositoryMissing: true }), false), true);
  assert.equal(missingRepository(ws({ repositoryMissing: true }), true), false);
  assert.equal(missingRepository(ws({ repositoryMissing: true, phase: "Off" }), false), false);
  assert.equal(missingRepository(ws({}), false), false);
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

test("a new sandbox is named after its project", () => {
  const of = (project: string, ...taken: string[]) => sandboxName(project, taken.map((name) => ({ name })));
  assert.equal(of("Holiday plans"), "holiday-plans");
  assert.equal(of("My_Repo.js"), "my-repo-js");
  assert.equal(of("42-answers"), "answers");
  assert.equal(of("x-proxy-proxy"), "x");
  assert.equal(of("shop", "shop", "shop-2"), "shop-3");
  // Nothing to go by, or a name the server keeps for itself.
  for (const none of ["", "123", "---", "home-page"]) assert.equal(of(none), "sandbox", none);
  assert.equal(of("", "sandbox"), "sandbox-2");
  // The server says how long a name may be.
  assert.equal(sandboxName("abcdefgh", [], 7), "abcd");
  assert.equal(sandboxName("a".repeat(40), []).length, 22);
});

test("what a sandbox's projects share", () => {
  assert.match(sharedText(true), /GitHub sign-in and cost limit\.$/);
  assert.match(sharedText(false), /disk and GitHub sign-in\.$/);
  assert.match(keptNameText("notes"), /"notes" is kept/);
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

test("the card leaves out only what it words itself", () => {
  const oom = "The sandbox ran out of memory and restarted on 24 Dec at 21:14 UTC.";
  const notCloned = "the repository was not cloned at the last start: for a private one, run kaw-github-login";
  assert.equal(shownMessage(oom), oom);
  assert.equal(shownMessage(notCloned), "");
  assert.equal(shownMessage(`${oom} Also: ${notCloned}`), oom);
});

test("a message is shown as a sentence, unless it repeats that the sandbox starts", () => {
  assert.equal(shownMessage("proxy: ImagePullBackOff"), "Proxy: ImagePullBackOff.");
  assert.equal(shownMessage(""), "");
  assert.equal(startingMessage("waiting for the sandbox to answer"), "");
  assert.equal(startingMessage("sandbox: no node has room"), "Sandbox: no node has room.");
});

test("which of the plugin's screens the address is", () => {
  const at = (path: string, search = "") => placeOf(`/h/home/plugin/kube-agent-workspaces/surface/${path}`, search);
  assert.deepEqual(at("workspaces"), { screenId: "workspaces" });
  assert.deepEqual(at("project", "?param.id=p1&param.name=notes"), { screenId: "project", id: "p1" });
  assert.equal(placeOf("/h/x/workspace/1", ""), null);
  assert.equal(placeOf("/h/x/plugin/other/surface/workspaces", ""), null);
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

test("the server of a typed address, and what a sandbox reaches", () => {
  assert.equal(serverOf(" https://Codeberg.org:443/a/b.git "), "codeberg.org");
  assert.equal(serverOf("https://git.lan:3443/a/b"), "git.lan:3443");
  // Written so that it isn't the name shown: what the URL means is what is opened.
  assert.equal(serverOf("https://codeberg.org@evil.example.org/a"), "evil.example.org");
  for (const url of ["", "codeberg.org/a", "http://codeberg.org/a", "ssh://codeberg.org/a", "git@codeberg.org:a/b"]) assert.equal(serverOf(url), null, url);
  for (const input of ["codeberg.org", "Codeberg.org/a/b", "https://codeberg.org/a/b"]) assert.deepEqual(typedServer(input), { server: "codeberg.org" }, input);
  for (const input of ["", "git@codeberg.org:a", "http://codeberg.org", "ssh://codeberg.org", "https://token@codeberg.org"]) assert.ok("error" in typedServer(input), input);
  assert.ok(isOpen(ws({}), "github.com"));
  assert.ok(isOpen(ws({ gitServers: ["codeberg.org"] }), "codeberg.org"));
  assert.ok(!isOpen(ws({}), "codeberg.org"));
  assert.deepEqual(newWorkspace("d", defaultOptions, ["codeberg.org"]), { name: "d", gitServers: ["codeberg.org"] });
});

test("what is said about a typed address", () => {
  const look = (state: "open" | "login" | "private" | "moved" | "unreachable", host = "git.example.org") => lookText({ host, state, to: "new.example.org" });
  assert.equal(look("open"), null);
  assert.equal(look("private")?.refused, true);
  assert.match(look("private")!.text, /accounts\.gitServers/);
  assert.deepEqual(look("moved"), { text: "This address leads to new.example.org. Use that one.", refused: true });
  assert.deepEqual(look("unreachable"), { text: "git.example.org can't be reached.", refused: false });
  assert.equal(look("login")?.refused, false);
  // GitHub has the sign-in in the sandbox.
  assert.equal(look("login", "github.com"), null);
});

test("a call to the server half that fails says so in words", async (t) => {
  const logged = t.mock.method(console, "error", () => {});
  assert.equal(await plain(async (n: number) => n + 1)(1), 2);
  const refused = new Error('Request failed: [ { "origin": "string" } ]');
  await assert.rejects(plain(async () => Promise.reject(refused))(undefined), { message: "Something went wrong here. Try again." });
  assert.equal(logged.mock.calls[0]!.arguments[1], refused);
});

test("the sandboxes as the menu lists them", () => {
  const sandbox = (name: string, phase: Workspace["phase"], waitsForRoom?: boolean) =>
    ({ name, phase, serverID: `id-${name}`, createdAt: "t", ...(waitsForRoom ? { waitsForRoom } : {}) }) as Workspace;
  const workspaces = [sandbox("shop", "Off"), sandbox("notes", "Starting", true), sandbox("gone", "Running")];
  const kept = new Map<string, string>();
  const storage = { getItem: (k: string) => kept.get(k) ?? null, setItem: (k: string, v: string) => void kept.set(k, v) };
  addDeleting(storage, workspaces[2]!);
  assert.deepEqual(menuSandboxes(workspaces, storage), [
    { id: "id-notes", label: "notes", state: "Waiting for room", tone: "busy" },
    { id: "id-shop", label: "shop", state: "Stopped", tone: "stopped" },
  ]);
});

test("says when a kept disk goes", () => {
  const now = Date.parse("2026-12-26T12:00:00Z");
  const day = 86400000;
  // The day and month as the machine writes them.
  assert.match(deletionText("2027-01-09T12:00:00Z", now), /^Deleted for good on \D*9\D*$/);
  assert.match(deletionText("2028-01-09T12:00:00Z", now), /2028/);
  assert.equal(deletionSoon(new Date(now + 3 * day + 1000).toISOString(), now), false);
  assert.equal(deletionSoon(new Date(now + 3 * day).toISOString(), now), true);
  assert.equal(deletionSoon(new Date(now - day).toISOString(), now), true);
  assert.equal(keptFor(undefined), "");
  assert.equal(keptFor(1), " for 1 day");
  assert.equal(keptFor(14), " for 14 days");
});
