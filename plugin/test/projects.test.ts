import assert from "node:assert/strict";
import { mkdtemp, readFile, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { test } from "node:test";
import { failure } from "../server/failure.ts";
import { createProjects, prune, type Paseo, type Project, type Projects } from "../server/projects.ts";
import { checkProject, freeName, projectsAdd, projectsState, repositoryName, slug, type Added, type Stored, placeFor } from "../shared/projects.ts";

const project = (path: string, name?: string): Project => ({
  projectId: `id:${path}`,
  projectDisplayName: path.split("/").pop()!,
  projectCustomName: name ?? null,
  projectRootPath: path,
  projectKind: "non_git",
});

interface Box {
  online: boolean;
  projects: Project[];
  calls: string[];
  // What the next creation does instead of working.
  answer?: (path: string) => { error: string; errorCode?: string } | undefined;
  branches?: string[];
  // How long a creation takes.
  takes?: number;
  unnameable?: boolean;
}

// The home server's connection, as far as the worker uses it.
function fakePaseo(boxes: Record<string, Box>): Paseo {
  const api = (box: Box): Projects => {
    const make = async (call: string, path: string) => {
      box.calls.push(call);
      if (box.takes) await new Promise((resolve) => setTimeout(resolve, box.takes));
      const refused = box.answer?.(path);
      if (refused) return { project: null, errorCode: null, ...refused };
      const made = project(path);
      box.projects.push(made);
      return { project: made, error: null };
    };
    return {
      list: async () => ({ projects: box.projects.map((p) => ({ ...p })) }),
      createDirectory: ({ parentPath, name }) => make(`create ${name}`, `${parentPath}/${name}`),
      clone: ({ repo, targetDirectory }) => make(`clone ${repo}`, `${targetDirectory}/${repositoryName(repo)}`),
      add: (cwd) => make(`add ${cwd}`, cwd),
      switchBranch: async (_, branch) => ({ success: box.branches?.includes(branch) ?? false }),
      rename: async (id, name) => {
        box.calls.push(`rename ${name}`);
        if (box.unnameable) throw new Error("renameProject rejected");
        box.projects.find((p) => p.projectId === id)!.projectCustomName = name;
      },
    };
  };
  return {
    projects: api({ online: true, projects: [], calls: [] }),
    hosts: {
      list: async () => ({ hosts: Object.entries(boxes).map(([serverId, b]) => ({ serverId, status: b.online ? "online" : "offline" })) }),
      client: async (id) => ({ projects: api(boxes[id]!), dispose: async () => {} }),
    },
  };
}

const box = (with_: Partial<Box> = {}): Box => ({ online: true, projects: [], calls: [], ...with_ });
const file = async () => join(await mkdtemp(join(tmpdir(), "kaw-")), "kaw-projects.json");
const folder = (name: string, more: Partial<Added> = {}): Added => ({ serverID: "a", sandbox: "one", kind: "folder", name, ...more });
const clone = (url: string, more: Partial<Added> = {}): Added => folder("", { kind: "clone", url, ...more });
const make = async (at?: string, now?: () => number) => createProjects({ file: at ?? (await file()), every: 0, now });
const only = async (projects: ReturnType<typeof createProjects>, paseo: Paseo) => (await projects.state(paseo)).pending[0]!;

test("waits for the sandbox, then creates and names the project", async () => {
  const a = box({ online: false });
  const paseo = fakePaseo({ a });
  const projects = await make();
  assert.equal((await projects.add(paseo, folder(" My Shop "))).ok, true);
  await projects.run();
  assert.deepEqual(a.calls, []);
  assert.equal((await only(projects, paseo)).state, "waiting");

  a.online = true;
  await projects.run();
  assert.deepEqual(a.calls, ["create my-shop", "rename My Shop"]);
  const { pending, known } = await projects.state(paseo);
  assert.equal(pending[0]!.state, "done");
  assert.equal(pending[0]!.projectId, "id:/workspace/my-shop");
  assert.deepEqual(known.a, [{ id: "id:/workspace/my-shop", name: "My Shop", path: "/workspace/my-shop", kind: "non_git" }]);
});

test("does it once, whoever asks, and one per sandbox at a time", async () => {
  const a = box();
  const b = box();
  const paseo = fakePaseo({ a, b });
  const projects = await make();
  await projects.add(paseo, folder("one"));
  await projects.add(paseo, folder("two"));
  await projects.add(paseo, folder("three", { serverID: "b" }));
  await Promise.all([projects.run(), projects.run()]);
  assert.deepEqual([a.calls, b.calls], [["create one"], ["create three"]]);
  await projects.run();
  assert.deepEqual(a.calls, ["create one", "create two"]);
});

test("goes on after a restart", async () => {
  const at = await file();
  const a = box({ online: false });
  const paseo = fakePaseo({ a });
  await (await make(at)).add(paseo, folder("shop"));
  // As if it had been stopped while creating, after the sandbox had done it.
  const kept = JSON.parse(await readFile(at, "utf8")) as Stored;
  Object.assign(kept.pending[0]!, { state: "working", started: true });
  await writeFile(at, JSON.stringify(kept));
  a.online = true;
  a.projects.push(project("/workspace/shop"));

  const again = await make(at);
  await again.run();
  assert.deepEqual(a.calls, [], "nothing runs before somebody lends a connection");
  await again.state(paseo);
  await again.run();
  assert.deepEqual(a.calls, []);
  assert.equal((await only(again, paseo)).state, "done");
});

test("a broken file counts as empty", async () => {
  const at = await file();
  await writeFile(at, "{");
  assert.deepEqual(await (await make(at)).state(fakePaseo({})), { pending: [], known: {} });
});

test("a project that was there before is left alone", async () => {
  const a = box({ online: false });
  const paseo = fakePaseo({ a });
  const projects = await make();
  await projects.add(paseo, clone("https://example.com/you/shop.git"));
  a.online = true;
  a.projects.push(project("/workspace/shop", "Theirs"));
  await projects.run();
  assert.deepEqual(a.calls, []);
  assert.equal((await only(projects, paseo)).failure?.code, "exists");
});

test("an answer that got lost", async () => {
  const a = box();
  const paseo = fakePaseo({ a });
  const projects = await make();
  a.answer = (path) => {
    a.projects.push(project(path));
    return { error: "No response to project.github.clone" };
  };
  await projects.add(paseo, clone("https://example.com/you/shop"));
  await projects.run();
  assert.equal((await only(projects, paseo)).state, "done");
});

test("a failure is kept until it is tried again", async () => {
  const a = box();
  const paseo = fakePaseo({ a });
  const projects = await make();
  a.answer = () => ({ error: "Cloning into 'x'...\nfatal: could not read Username for 'https://github.com': no terminal" });
  const added = await projects.add(paseo, clone("https://github.com/you/shop.git", { name: "Shop" }));
  assert.ok(added.ok);
  await projects.run();
  await projects.run();
  assert.equal(a.calls.length, 1);
  assert.equal((await only(projects, paseo)).failure?.code, "signin");

  delete a.answer;
  await projects.retry(paseo, added.id);
  await projects.run();
  assert.equal((await only(projects, paseo)).state, "done");
  assert.deepEqual(a.calls.slice(2), ["rename Shop"]);
  await projects.forget(paseo, added.id);
  assert.deepEqual((await projects.state(paseo)).pending, []);
});

// The sandbox's new proxy may not be there yet when its access was just changed.
test("after a change of access it tries until the new proxy is there", async () => {
  const refused = { error: "fatal: unable to access 'x': CONNECT tunnel failed, response 403" };
  let tries = 0;
  const a = box({ answer: () => (++tries < 4 ? refused : undefined) });
  const paseo = fakePaseo({ a });
  const projects = createProjects({ file: await file(), every: 0, pause: 1 });
  await projects.add(paseo, clone("https://codeberg.org/you/shop", { accessChanged: true }));
  await projects.run();
  assert.equal(tries, 4);
  assert.equal((await only(projects, paseo)).state, "done");
});

test("it gives up after two minutes, and does not repeat what stays wrong", async () => {
  let time = 0;
  let tries = 0;
  const refused = () => ((tries += 1), (time += 50_000), { error: "fatal: x: response 403" });
  const a = box({ answer: refused });
  const paseo = fakePaseo({ a });
  const projects = createProjects({ file: await file(), every: 0, pause: 1, now: () => time });
  const added = await projects.add(paseo, clone("https://codeberg.org/you/shop", { accessChanged: true }));
  assert.ok(added.ok);
  await projects.run();
  assert.equal(tries, 3);
  assert.equal((await only(projects, paseo)).failure?.code, "blocked");
  // Without a change of access: once.
  await projects.retry(paseo, added.id);
  await projects.run();
  assert.equal(tries, 4);
  // With one, the two minutes start anew.
  await projects.retry(paseo, added.id, undefined, true);
  await projects.run();
  assert.equal(tries, 7);
  // A folder that is there stays there.
  a.answer = () => ((tries += 1), { error: "Checkout path already exists: /workspace/shop" });
  await projects.retry(paseo, added.id, undefined, true);
  await projects.run();
  assert.equal(tries, 8);
});

test("a project taken off the list is not tried again", async () => {
  let tries = 0;
  const a = box();
  const paseo = fakePaseo({ a });
  const projects = createProjects({ file: await file(), every: 0, pause: 20 });
  const added = await projects.add(paseo, clone("https://codeberg.org/you/shop", { accessChanged: true }));
  assert.ok(added.ok);
  a.answer = () => ((tries += 1), void projects.forget(paseo, added.id), { error: "response 403" });
  await projects.run();
  assert.equal(tries, 1);
});

test("takes the folder that is there if asked to", async () => {
  const a = box({ answer: () => ({ error: "Directory already exists", errorCode: "directory_exists" }) });
  const paseo = fakePaseo({ a });
  const projects = await make();
  const added = await projects.add(paseo, folder("shop"));
  assert.ok(added.ok);
  await projects.run();
  assert.equal((await only(projects, paseo)).failure?.code, "exists");
  delete a.answer;
  await projects.retry(paseo, added.id, "existing");
  await projects.run();
  assert.deepEqual(a.calls.slice(1), ["add /workspace/shop"]);
  assert.equal((await only(projects, paseo)).state, "done");
});

test("a sandbox that went away is waited for", async () => {
  const a = box();
  const paseo = fakePaseo({ a });
  const projects = await make();
  a.answer = () => {
    a.online = false;
    return { error: "Host a is offline" };
  };
  await projects.add(paseo, folder("shop"));
  await projects.run();
  assert.equal((await only(projects, paseo)).state, "waiting");
});

test("goes on by itself after the sandbox went away while it worked", async (t) => {
  const a = box({ takes: 50 });
  const paseo = fakePaseo({ a });
  const projects = createProjects({ file: await file(), every: 5 });
  t.after(() => projects.stop());
  let tries = 0;
  a.answer = () => {
    if (tries++) return undefined;
    a.online = false;
    setTimeout(() => (a.online = true), 30);
    return { error: "Host a is offline" };
  };
  await projects.add(paseo, folder("shop"));
  // Nothing asks meanwhile. Waited for, not a fixed time: each step writes the file.
  for (const end = Date.now() + 10_000; !a.projects.length && Date.now() < end; ) await new Promise((resolve) => setTimeout(resolve, 10));
  assert.equal(a.calls.filter((c) => c === "create shop").length, 2);
  assert.equal(a.projects.length, 1);
});

test("a failed rename still counts as done", async () => {
  const a = box({ unnameable: true });
  const paseo = fakePaseo({ a });
  const projects = await make();
  await projects.add(paseo, folder("My Shop"));
  await projects.run();
  const entry = await only(projects, paseo);
  assert.deepEqual([entry.state, entry.projectId], ["done", "id:/workspace/my-shop"]);
});

test("a branch that isn't there doesn't undo the project", async () => {
  const a = box({ branches: ["next"] });
  const paseo = fakePaseo({ a });
  const projects = await make();
  await projects.add(paseo, clone("https://example.com/you/shop", { branch: "next" }));
  await projects.add(paseo, clone("https://example.com/you/blog", { branch: "gone" }));
  await projects.run();
  await projects.run();
  const { pending } = await projects.state(paseo);
  assert.deepEqual(pending.map((p) => [p.state, p.noBranch]), [["done", false], ["done", true]]);
  assert.ok(!a.calls.some((c) => c.startsWith("rename")), "the folder's name is the project's");
});

test("the same name or folder twice in a sandbox is refused", async () => {
  const a = box({ projects: [project("/workspace/blog", "My Blog")] });
  const b = box();
  const paseo = fakePaseo({ a, b });
  const projects = await make();
  const error = async (input: Added) => {
    const result = await projects.add(paseo, input);
    return result.ok ? "" : result.error;
  };
  assert.equal(await error(folder("My Blog")), "one already has a project named My Blog. Choose another name or another sandbox.");
  assert.equal(await error(clone("https://example.com/you/blog.git", { name: "Other" })), "one already has a project named blog. Choose another sandbox.");
  assert.equal(await error(folder("My Blog", { serverID: "b" })), "");
  // Two at once: only one gets the name.
  const both = await Promise.all([error(folder("Shop!")), error(folder("Shop!"))]);
  assert.equal(both.filter(Boolean).length, 1);
  // Another name with the same folder gets the next one.
  assert.equal(await error(folder("shop?")), "");
  assert.equal(await error(folder("blog")), "");
  const { pending } = await projects.state(paseo);
  assert.deepEqual(pending.filter((p) => p.serverID === "a").map((p) => p.folder), ["shop", "shop-2", "blog-2"]);
});

test("a Paseo that can't add projects says so", async () => {
  const paseo = { ...fakePaseo({}), projects: {} };
  assert.deepEqual(await (await make()).add(paseo, folder("x")), { ok: false, error: "This Paseo can't add projects from here." });
});

test("what goes from the list", () => {
  const entry = (id: string, more: object) => ({
    id, serverID: id, sandbox: id, kind: "folder" as const, name: id, folder: id,
    createdAt: 0, listed: false, state: "waiting" as const, ...more,
  });
  const minute = 60_000;
  const kept = prune(
    {
      version: 1,
      pending: [
        entry("new", {}),
        entry("here", {}),
        entry("gone", { listed: true }),
        entry("done", { state: "done", listed: true, doneAt: 0 }),
      ],
      known: { here: [], gone: [] },
    },
    new Set(["here", "done"]),
    14 * minute,
  );
  assert.deepEqual(kept.pending.map((p) => [p.id, p.listed]), [["new", false], ["here", true]]);
  assert.deepEqual(Object.keys(kept.known), ["here"]);
  assert.deepEqual(prune(kept, new Set(["here"]), 16 * minute).pending.map((p) => p.id), ["here"]);
});

test("why it failed", () => {
  const code = (text: string, url = "https://git.example.com/you/x", errorCode?: string) => failure(text, url, errorCode).code;
  assert.equal(code("Checkout path already exists: /workspace/x"), "exists");
  assert.equal(code("whatever", "", "directory_exists"), "exists");
  assert.equal(code("Directory not found", "", "directory_not_found"), "other");
  const login = "fatal: could not read Username for 'https://github.com': terminal prompts disabled";
  assert.equal(code(login, "https://github.com/you/x"), "signin");
  assert.equal(code("fatal: Authentication failed for 'https://github.com/you/x/'", "https://GitHub.com/you/x"), "signin");
  assert.equal(code(login), "private");
  assert.equal(code("fatal: unable to access 'https://x/': Received HTTP code 403 from proxy after CONNECT: response 403"), "blocked");
  assert.equal(code("fatal: unable to access 'https://x/': The requested URL returned error: 403"), "blocked");
  assert.equal(code("fatal: unable to access 'https://x/': Could not resolve host: x"), "blocked");
  // As git says it behind our proxy (test/git-servers.sh): a server that isn't open, one that
  // can't be reached or whose name leads inside, and a push.
  assert.equal(code("fatal: unable to access 'https://gitlab.com/a/b.git/': CONNECT tunnel failed, response 403"), "blocked");
  assert.equal(code("remote: bad gateway\nfatal: unable to access 'https://priv.lab/team/repo.git/': The requested URL returned error: 502"), "unreachable");
  assert.equal(code("remote: Repository not found.\nfatal: repository 'https://x/y/' not found"), "notfound");
  assert.equal(code("No response to project.github.clone"), "timeout");
  assert.equal(code("Git command timed out"), "timeout");
  assert.deepEqual(failure("Cloning into 'x'...\nfatal: early EOF\n"), { code: "other", text: "early EOF" });
  assert.deepEqual(failure("  something else "), { code: "other", text: "something else" });
});

test("names", () => {
  assert.equal(repositoryName("https://example.com/you/Online-Shop.git/"), "Online-Shop");
  assert.equal(slug("My Shop 2!"), "my-shop-2");
  assert.equal(slug("2024 --"), "");
  assert.equal(slug("a".repeat(30)).length, 25);
  assert.equal(freeName("x", (n) => n === "x" || n === "x-2"), "x-3");
});

test("what is checked before anything happens", () => {
  const ok = (input: object) => checkProject({ kind: "clone", name: "", url: "https://example.com/you/x", ...input });
  assert.equal(ok({}), "");
  assert.equal(ok({ kind: "folder", name: "Any / name." }), "");
  assert.match(ok({ kind: "folder", name: " " }), /a name/);
  assert.match(ok({ name: "x".repeat(101) }), /100/);
  for (const url of ["", "example.com/x", "git@example.com:you/x", "https://example.com", "https://example.com/", "https://example.com/a b", "https://example.com/x?y", "https://token@example.com/x"]) {
    assert.match(ok({ url }), /https/, url);
  }
  for (const branch of ["-x", "a b"]) assert.match(ok({ branch }), /branch/, branch);
  assert.match(checkProject({ kind: "existing", name: "../x" }), /without/);
  for (const url of ["https://example.com/..", "https://example.com/x/.git"]) {
    assert.match(checkProject({ kind: "existing", name: "x", url }), /https/, url);
  }
});

test("the calls' schemas", () => {
  assert.equal(projectsAdd.input.safeParse(folder("x")).success, true);
  assert.equal(projectsAdd.input.safeParse(folder("x", { serverID: "" })).success, false);
  assert.equal(projectsAdd.output.safeParse({ ok: false }).success, false);
  assert.equal(projectsState.input.safeParse({}).success, true);
});

test("why a sandbox can't take a project", () => {
  const known = [{ id: "1", name: "My Shop", path: "/workspace/my-shop", kind: "git" as const }];
  const of = (name: string, kind: "folder" | "clone" = "folder", url?: string) => placeFor({ sandbox: "one", kind, name, url }, known, [{ name: "api", folder: "api" }]);
  assert.deepEqual(of("Notes"), { name: "Notes", folder: "notes" });
  assert.deepEqual(of("my shop"), { name: "my shop", folder: "my-shop-2" });
  assert.deepEqual(of("api"), { error: "one already has a project named api. Choose another name or another sandbox." });
  assert.deepEqual(of("", "clone", "https://h/o/api.git"), { error: "one already has a project named api. Choose another sandbox." });
});
