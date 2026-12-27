import assert from "node:assert/strict";
import { test } from "node:test";
import type { Workspace } from "../client/api.ts";
import { addDeleting, costText, defaultOptions, deletionSoon, deletionText, keptFor, menuSandboxes, diskKey, dollars, guard, hideHost, isDeleting, keptNameText, missingRepository, newWorkspace, placeOf, plain, pollInterval, pruneDeleting, repositoryPath, repositoryText, sandboxName, sharedText, shownMessage, sizeText, sizeValue, startingMessage, toggle, unlisted, isOpen, lookText, serverOf, typedServer, accountName, foundKey, presetAccount, sandboxChange, searchQuery, httpsAddress, usedByText, withAccount } from "../client/model.ts";
import type { GitAccount } from "../client/api.ts";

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
  assert.match(sharedText(true), /Git accounts and cost limit\.$/);
  assert.match(sharedText(false), /disk and Git accounts\.$/);
  assert.match(keptNameText("notes"), /"notes" is kept/);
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
  for (const input of ["", "git@codeberg.org", "http://codeberg.org", "ssh://codeberg.org", "https://token@codeberg.org"]) assert.ok("error" in typedServer(input), input);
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
  assert.match(look("login", "github.com")!.text, /Choose an account on github\.com\./);
});

test("a call to the server half that fails says so in words", async (t) => {
  const logged = t.mock.method(console, "error", () => {});
  assert.equal(await plain(async (n: number) => n + 1)(1), 2);
  const refused = new Error('Request failed: [ { "origin": "string" } ]');
  await assert.rejects(plain(async () => Promise.reject(refused))(undefined), { message: "Something went wrong here. Try again." });
  assert.equal(logged.mock.calls[0]!.arguments[1], refused);
});

const account = (id: string, login: string, server = "https://github.com"): GitAccount => ({
  id, login, server, kind: server === "https://github.com" ? "github" : "forgejo", pasted: true, signInNeeded: false, createdAt: "",
});
const [ann, bo, forge] = [account("a1", "ann"), account("a2", "bo"), account("a3", "ann", "https://git.example.org")];
const all = [ann, bo, forge];

test("which account a repository gets until one is chosen", () => {
  const found = (visibility: string, canPush: boolean) => ({ account: "a2", visibility, canPush });
  // The one that found it, if it is private or can be pushed to; someone else's public one needs none.
  assert.equal(presetAccount(all, "github.com", found("private", false)), "a2");
  assert.equal(presetAccount(all, "github.com", found("public", true)), "a2");
  assert.equal(presetAccount(all, "github.com", found("public", false)), null);
  // A pasted address no account found: the only account on its server, else the user chooses.
  assert.equal(presetAccount(all, "git.example.org", undefined), "a3");
  assert.equal(presetAccount(all, "github.com", undefined), null);
  assert.equal(presetAccount(all, "codeberg.org", undefined), null);
});

test("what Create changes for a sandbox", () => {
  const box = (gitAccounts: string[] = [], gitServers: string[] = []) => ({ name: "dev", gitAccounts, gitServers });
  assert.deepEqual(sandboxChange(all, box(), "git.example.org", forge), {
    note: "dev can't use ann on git.example.org yet. All projects in dev will be able to.",
    action: "Allow and create",
  });
  assert.equal(sandboxChange(all, box(["a1"]), "github.com", bo).action, "Switch and create");
  assert.match(sandboxChange(all, box(["a1"]), "github.com", bo).note, /^dev uses ann on github\.com\..*switch to bo\. To keep both, choose New sandbox\.$/);
  // Nothing changes: it has the account, or none is asked for and the server is open.
  for (const [workspace, host, chosen] of [[box(["a1"]), "github.com", ann], [box(["a3"]), "git.example.org", undefined], [box(), "github.com", undefined], [box([], ["codeberg.org"]), "codeberg.org", undefined], [box(), null, undefined]] as const) {
    assert.deepEqual(sandboxChange(all, workspace, host, chosen), { note: "", action: "Create project" });
  }
  assert.equal(sandboxChange(all, box(), "codeberg.org", undefined).note, "Its agents will be able to connect to codeberg.org.");
  // One per server: the other of the same server goes, those of other servers stay.
  assert.deepEqual(withAccount(all, ["a1", "a3"], bo), ["a2", "a3"]);
});

test("accounts in words, and what is searched for", () => {
  assert.equal(accountName(forge), "ann on git.example.org");
  assert.equal(usedByText([{ name: "dev", gitAccounts: ["a1"] }, { name: "shop" }], "a1"), "Used by dev");
  assert.equal(usedByText([], "a1"), "Not used by any sandbox");
  assert.equal(searchQuery(" tools "), "tools");
  assert.equal(searchQuery("https://git.example.org/ann/tools.git"), "ann/tools");
  assert.equal(foundKey("https://Git.example.org/Ann/Tools.git/"), foundKey("https://git.example.org/ann/tools"));
});

test("SSH forms of an address become https", () => {
  for (const [typed, url] of [
    ["git@github.com:ann/tools.git", "https://github.com/ann/tools.git"],
    ["ann@git.example.org:team/sub/repo", "https://git.example.org/team/sub/repo"],
    ["git@Git.example.org:/srv/repo.git", "https://git.example.org/srv/repo.git"],
    ["ssh://git@git.example.org:2222/ann/tools.git", "https://git.example.org/ann/tools.git"],
    ["ssh://git.example.org/ann/tools/", "https://git.example.org/ann/tools"],
    ["git://git.kernel.org/pub/scm/git.git", "https://git.kernel.org/pub/scm/git.git"],
  ]) {
    assert.equal(httpsAddress(typed!), url, typed);
  }
  for (const typed of [
    "", "/home/ann/repo", "./repo", "C:\\repo", "file:///tmp/repo", "https://git.example.org/a", "git@git.example.org", "git@git.example.org:",
    "git.example.org:ann/tools", "git@10.0.0.1:ann/tools", "ssh://git@[::1]/ann/tools", "git@localhost:ann/tools", "-oProxyCommand=x@git.example.org:a",
    "git@-host.example.org:a", "git@git.example.org:-a/b", "ssh://-u@git.example.org/a", "git@git.example.org:a/../b", "git@git.example.org:~ann/repo",
    "git@git.example.org:a b", "ssh://git.example.org/a?x=1",
  ]) {
    assert.equal(httpsAddress(typed), null, typed);
  }
  assert.deepEqual(typedServer("git@git.example.org:ann/tools.git"), { server: "git.example.org" });
  assert.deepEqual(typedServer("ssh://git@codeberg.org:22/a/b"), { server: "codeberg.org" });
  for (const typed of ["git@codeberg.org", "git@10.0.0.1:a", "ssh://codeberg.org"]) assert.ok("error" in typedServer(typed), typed);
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

test("the menu says what was asked for before it is seen, and why one waits", () => {
  const of = (w: Parameters<typeof ws>[0]) => menuSandboxes([ws(w)], undefined)[0]!;
  // Just asked to start, or to stop.
  assert.equal(of({ powerState: "On", phase: "Off" }).state, "Starting…");
  assert.equal(of({ powerState: "On", phase: "Off" }).tone, "busy");
  assert.equal(of({ powerState: "Off", phase: "Running" }).state, "Stopping…");
  assert.equal(of({ phase: "Starting", waitsForRoom: true, message: "no room for more memory" }).note, "No room for more memory.");
  assert.equal(of({ phase: "Error", message: "it broke" }).note, "It broke.");
  // What a starting one is waiting for says nothing the state doesn't.
  assert.equal(of({ phase: "Starting", message: "waiting for the sandbox" }).note, undefined);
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
