// The rules of "My setup": every row of the design's table (docs/research/my-files.md, "Both
// interfaces"), the checks of a path, what is typed and saving.
import assert from "node:assert/strict";
import { test } from "node:test";
import { ApiError, type KeptFile, type PutSetupFile, type SandboxSetup, type Setup, type SetupFile, type Workspace } from "../client/api.ts";
import {
  arrival,
  asks,
  cardNotes,
  checkPath,
  checkPlace,
  draftOf,
  drafts,
  duration,
  fileLine,
  footer,
  rebased,
  runView,
  save,
  saysTakenOut,
  scriptLine,
  scriptName,
  stale,
  start,
  text,
  type Draft,
} from "../client/setup/model.ts";

const box = (w: Partial<Workspace> = {}): Workspace => ({
  name: "notes",
  repository: null,
  profile: "default",
  storage: "10Gi",
  grants: [],
  powerState: "On",
  phase: "Running",
  message: "",
  serverID: "s",
  createdAt: "",
  useSetup: true,
  ...w,
});
const said = (a: Partial<SandboxSetup> = {}): SandboxSetup => ({ answered: true, version: "v1", full: false, kept: [], ...a });
const kept = (why: KeptFile["why"], path = ".npmrc"): KeptFile => ({ path, why, seen: "abc" });
const read = (w: Workspace, a: SandboxSetup | undefined, something = true) =>
  cardNotes(w, a, something).map((n) => [text(n), n.button?.label]);
const run = (state: "running" | "done" | "failed" | "killed" | "interrupted", seconds = 240) => said({ script: { state, seconds, output: "out", since: "2027-01-01T10:42:00" } });

test("a kept file is said as the table says it, with its button", () => {
  assert.deepEqual(read(box({ name: "blog" }), said({ kept: [kept("changed", ".claude/settings.json")] })), [
    ["~/.claude/settings.json was changed in blog, so it stays as it is there.", "Use mine"],
  ]);
  assert.deepEqual(read(box({ name: "blog" }), said({ kept: [kept("there")] })), [["blog already had its own ~/.npmrc, so yours isn't used there.", "Use mine"]]);
  assert.deepEqual(read(box({ name: "blog" }), said({ kept: [kept("deleted", ".local/bin/today")] })), [
    ["~/.local/bin/today was deleted in blog, so it stays away.", "Use mine"],
  ]);
  assert.deepEqual(read(box({ name: "blog" }), said({ kept: [kept("blocked", ".foo/a")] })), [
    ["~/.foo/a can't be put into blog, because something else is there.", undefined],
  ]);
});

test("with the switch off, what stayed can be removed", () => {
  const notes = cardNotes(box({ name: "blog", useSetup: false }), said({ kept: [kept("changed", ".claude/settings.json")] }), true);
  assert.equal(text(notes[0]!), "~/.claude/settings.json was changed in blog, so it is still there.");
  assert.deepEqual(notes[0]!.button, { label: "Remove", act: { kind: "remove", path: ".claude/settings.json", seen: "abc" } });
});

test("the button sends what the sentence was made of", () => {
  const notes = cardNotes(box(), said({ kept: [kept("changed")] }), true);
  assert.deepEqual(notes[0]!.button!.act, { kind: "use", path: ".npmrc", seen: "abc" });
});

test("more than two kept files are one line", () => {
  const five = ["a", "b", "c", "d", "e"].map((p) => kept("changed", p));
  assert.deepEqual(read(box({ name: "blog" }), said({ kept: five })), [["5 files stay as they are in blog.", "Show"]]);
  assert.equal(cardNotes(box(), said({ kept: five.slice(0, 2) }), true).length, 2);
});

test("the script's states", () => {
  assert.deepEqual(read(box(), run("failed")), [["Your setup script failed in notes.", "Show"]]);
  assert.deepEqual(read(box(), run("killed")), [["Your setup script needed more memory than notes has.", "Show"]]);
  assert.deepEqual(read(box(), run("interrupted")), [["notes restarted while your setup script ran.", "Run again"]]);
  assert.deepEqual(read(box(), run("running")), [["Your setup script has been running in notes for 4 minutes.", "Show"]]);
  assert.deepEqual(read(box(), run("done")), []);
  assert.deepEqual(read(box({ useSetup: false }), run("failed")), []);
});

test("a full disk", () => {
  assert.deepEqual(read(box(), said({ full: true })), [["The disk of notes is full, so not all of your files are there.", "Add disk space"]]);
});

test("a pod from before, an old image, no answer and a stopped sandbox", () => {
  assert.deepEqual(read(box({ setup: "restart" }), undefined), [["notes gets your setup after a restart.", "Restart"]]);
  assert.deepEqual(read(box(), said({ answered: false, problem: "restart" })), [["notes gets your setup after a restart.", "Restart"]]);
  assert.deepEqual(read(box({ setup: "image" }), undefined), [["The image of notes is too old for this. Ask your administrator to update it.", undefined]]);
  assert.deepEqual(read(box(), said({ answered: false })), [["notes doesn't answer right now, so nothing was changed. Try again in a moment.", undefined]]);
  assert.deepEqual(read(box({ powerState: "Off", phase: "Off" }), undefined), [["notes is stopped. It gets your setup when it starts.", undefined]]);
});

test("nothing is said that is not known or does not matter", () => {
  // Not yet asked, starting, an old gateway.
  assert.deepEqual(read(box(), undefined), []);
  assert.deepEqual(read(box({ phase: "Starting" }), undefined), []);
  assert.deepEqual(read(box({ useSetup: undefined }), said({ kept: [kept("changed")] })), []);
  // An empty setup is missing nowhere.
  assert.deepEqual(read(box({ powerState: "Off", phase: "Off" }), undefined, false), []);
  assert.deepEqual(read(box(), said({ answered: false }), false), []);
  // Off, and nothing left in it.
  assert.deepEqual(read(box({ useSetup: false }), said({ answered: false })), []);
  assert.deepEqual(read(box({ useSetup: false, powerState: "Off", phase: "Off" }), undefined), []);
  assert.equal(asks(box({ useSetup: false })), true);
  assert.equal(asks(box({ setup: "image" })), false);
  assert.equal(asks(box({ useSetup: undefined })), false);
});

test("just switched off, with a script, it is said that the files are out", () => {
  const off = box({ useSetup: false });
  assert.equal(saysTakenOut(off, true, true), true);
  assert.equal(saysTakenOut(off, false, true), false);
  assert.equal(saysTakenOut(off, true, false), false);
  assert.equal(saysTakenOut(box(), true, true), false);
  assert.equal(saysTakenOut(box({ useSetup: false, powerState: "Off", phase: "Off" }), true, true), false);
});

test("the script's page says a sentence where there is no run", () => {
  const now = new Date("2027-01-01T12:00:00").getTime();
  assert.equal(runView(box({ powerState: "Off", phase: "Off" }), undefined, now).line, "notes is stopped. It gets your setup when it starts.");
  assert.equal(runView(box({ setup: "image" }), undefined, now).line, "The image of notes is too old for this. Ask your administrator to update it.");
  assert.equal(runView(box(), said({ answered: false }), now).line, "notes doesn't answer right now, so nothing was changed. Try again in a moment.");
  assert.deepEqual(runView(box(), said(), now), { name: "notes", line: "The script hasn't run here yet.", button: "run" });
  assert.deepEqual(runView(box(), run("done", 7), now), { name: "notes", word: "Done", tone: "success", line: "Today 10:42, took 7 seconds", output: "out", button: "run" });
  assert.equal(runView(box(), run("failed", 22), now).line, "Today 10:42, after 22 seconds");
  assert.equal(runView(box(), run("killed", 22), now).line, "Today 10:42, after 22 seconds. It needed more memory than notes has.");
  assert.equal(runView(box(), run("running"), now).line, "Today 10:42, running for 4 minutes");
  assert.equal(runView(box(), run("interrupted"), now).line, "Today 10:42. notes restarted while your setup script ran.");
});

test("paths are refused before they are sent, in the gateway's words", () => {
  const platform = "~/.paseo belongs to the platform, so it can't be part of your setup.";
  assert.equal(checkPath("~/.paseo/config.json"), platform);
  assert.equal(checkPath(".PASEO"), platform);
  assert.equal(checkPath("/etc/passwd"), "Files can only be in the home folder. Start the path with ~/.");
  assert.equal(checkPath("a/../b"), "Files can only be in the home folder. Start the path with ~/.");
  assert.equal(checkPath("a//b"), "This isn't a file name.");
  assert.equal(checkPath("a/"), "This isn't a file name.");
  assert.equal(checkPath("a\u0007"), "This isn't a file name.");
  assert.equal(checkPath("é".repeat(101)), "This path is too long: use at most 200 bytes.");
  assert.equal(checkPath(" ~/.npmrc "), "");
  const files: SetupFile[] = [
    { path: ".agents/skills", link: ".claude/skills", version: "1" },
    { path: ".npmrc", content: "", version: "2" },
  ];
  assert.equal(checkPlace(".npmrc", files, undefined), "Your setup already has ~/.npmrc.");
  assert.equal(checkPlace(".npmrc", files, ".npmrc"), "");
  assert.equal(checkPlace(".agents/skills/a", files, undefined), "~/.agents/skills is a link here, so nothing can be put below it.");
  assert.equal(checkPlace(".agents", files, undefined), "Your setup has files below ~/.agents, so it can't be a file or a link.");
});

test("words of the list", () => {
  const now = new Date("2027-01-01T12:00:00").getTime();
  assert.equal(fileLine({ path: "a", content: "a\nb\nc\n", version: "1", changedAt: "2027-01-01T08:00:00" }, now), "3 lines · changed today");
  assert.equal(fileLine({ path: "a", content: "a", version: "1", changedAt: "2026-12-28T08:00:00" }, now), "1 line · changed 28 December 2026");
  assert.equal(fileLine({ path: "a", link: ".claude/CLAUDE.md", version: "1" }, now), "The same as ~/.claude/CLAUDE.md");
  assert.equal(scriptName("# a comment\n\n  mise install\n"), "mise install");
  assert.equal(
    scriptLine("a\nb", [
      { name: "blog", word: "Done", line: "" },
      { name: "notes", word: "Failed", line: "" },
    ]),
    "2 lines · Done in blog, failed in notes",
  );
  assert.equal(
    footer({ size: 9000, limit: 900000 }, [box({ name: "blog" }), box(), box({ name: "shop-app", useSetup: false })]),
    "On in blog and notes. Off in shop-app. 9 KB of 900 KB used.",
  );
  assert.equal(duration(1), "1 second");
  assert.equal(duration(3700), "1 hour");
});

test("after saving, only a sandbox that says so has it", () => {
  const boxes = [box({ name: "blog" }), box(), box({ name: "old", setup: "restart" }), box({ name: "off", powerState: "Off", phase: "Off" }), box({ name: "not", useSetup: false })];
  const answers = new Map([
    ["blog", said({ version: "v2" })],
    ["notes", said({ version: "v1" })],
  ]);
  const early = arrival("Saved", boxes, answers, { version: "v2", path: ".npmrc" }, 2000);
  assert.equal(early.text, "Saved, and in blog");
  assert.equal(early.waiting, true);
  assert.deepEqual(early.notes.map(text), ["old gets your setup after a restart."]);
  const late = arrival("Saved", boxes, answers, { version: "v2" }, 15000);
  assert.deepEqual(late.notes.map(text), ["old gets your setup after a restart.", "It hasn't arrived in notes yet."]);
  answers.set("notes", said({ version: "v2", kept: [kept("changed")] }));
  const done = arrival("Saved", boxes, answers, { version: "v2", path: ".npmrc" }, 15000);
  assert.equal(done.waiting, false);
  assert.equal(done.text, "Saved, and in blog");
  const theirs = done.notes.find((n) => n.key === "notes")!;
  assert.deepEqual([text(theirs), theirs.button?.label], ["~/.npmrc was changed in notes, so it stays as it is there.", "Use mine"]);
  assert.equal(arrival("Deleted", [box()], new Map([["notes", said({ version: "v3" })]]), { version: "v3" }, 0).text, "Deleted, and gone from notes");
});

const store = () => {
  const held = new Map<string, string>();
  return { getItem: (k: string) => held.get(k) ?? null, setItem: (k: string, v: string) => void held.set(k, v), removeItem: (k: string) => void held.delete(k) };
};

test("what is typed survives a reload, and is listed until saved or thrown away", () => {
  const disk = store();
  const draft: Draft = { kind: "file", path: "~/.npmrc", content: "a", executable: false };
  const first = drafts(() => disk);
  first.set("new-file", draft);
  first.write("new-file");
  const second = drafts(() => disk);
  assert.deepEqual(second.get("new-file"), draft);
  assert.deepEqual(second.ids(), ["new-file"]);
  second.drop("new-file");
  assert.equal(second.get("new-file"), undefined);
  assert.deepEqual(drafts(() => disk).ids(), []);
  // A store that refuses: still there while the app runs.
  const full = drafts(() => ({ ...store(), setItem: () => { throw new Error("full"); } }));
  full.set("script", draft);
  full.write("script");
  assert.deepEqual(full.get("script"), draft);
});

const setup = (files: SetupFile[] = [], more: Partial<Setup> = {}): Setup => ({ version: "s1", size: 10, limit: 900000, example: "# About me", files, ...more });

test("a kept draft of an entry that changed or went says so", () => {
  const file: SetupFile = { path: ".npmrc", content: "a", version: "1" };
  const draft = { ...draftOf(setup([file]), "file:.npmrc")!, content: "mine" };
  assert.equal(stale(setup([file]), draft), null);
  assert.equal(stale(setup([{ ...file, content: "b", version: "2" }]), draft), "changed");
  assert.equal(stale(setup([]), draft), "gone");
  assert.equal(stale(setup([{ ...file, content: "mine", version: "3" }]), draft), "saved");
  assert.deepEqual(rebased(setup([{ ...file, version: "2" }]), draft).base, { path: ".npmrc", version: "2" });
  assert.equal(rebased(setup([]), draft).base, undefined);
});

function api(current: Setup, put?: (f: PutSetupFile) => void) {
  const sent: PutSetupFile[] = [];
  return {
    sent,
    setup: async () => current,
    putSetupFile: async (f: PutSetupFile) => {
      sent.push(f);
      put?.(f);
      return { version: "s2", size: 1, file: { path: f.path, version: "2" } };
    },
    putSetupScript: async () => ({ version: "s2", size: 1, script: { version: "2" } }),
  };
}

test("saving sends the version the text was made of, and a new path moves the file", async () => {
  const a = api(setup());
  const draft: Draft = { kind: "file", path: "~/b", content: "x", executable: true, base: { path: "a", version: "1" } };
  const result = await save(a, draft, [{ path: "a", content: "", version: "1" }]);
  assert.deepEqual(a.sent, [{ path: "b", version: "1", from: "a", content: "x", executable: true }]);
  assert.deepEqual(result.ok && result.draft.base, { path: "b", version: "2" });
});

test("a refused save says where, and sends nothing for a bad path", async () => {
  const a = api(setup(), () => {
    throw new ApiError("This file isn't text.", false, "invalid", "content");
  });
  assert.deepEqual(await save(a, { kind: "file", path: ".t3/x", content: "", executable: false }, []), {
    ok: false,
    field: "path",
    message: "~/.t3 belongs to the platform, so it can't be part of your setup.",
  });
  assert.equal(a.sent.length, 0);
  assert.deepEqual(await save(a, { kind: "file", path: "x", content: "", executable: false }, []), { ok: false, field: "content", message: "This file isn't text." });
  assert.equal((await save(a, { kind: "link", path: "x", content: "~/x", executable: false }, [])).ok, false);
});

test("409 keeps what is there in view; one whose answer was lost counts as saved", async () => {
  const changed = () => {
    throw new ApiError("This file was changed in another window.", false, "conflict");
  };
  const draft: Draft = { kind: "file", path: "a", content: "mine", executable: false, base: { path: "a", version: "1" } };
  const theirs = setup([{ path: "a", content: "theirs", version: "9" }]);
  const refused = await save(api(theirs, changed), draft, theirs.files);
  assert.deepEqual(refused, { ok: false, message: "This file was changed in another window.", current: theirs });
  const lost = setup([{ path: "a", content: "mine", version: "7" }]);
  const result = await save(api(lost, changed), draft, lost.files);
  assert.equal(result.ok && result.draft.base?.version, "7");
});

test("the start adds the text and three links, and leaves what is there", async () => {
  const a = api(setup([{ path: ".agents/skills/x/SKILL.md", content: "", version: "1" }]));
  await start(a);
  assert.deepEqual(a.sent, [
    { path: ".claude/CLAUDE.md", content: "# About me" },
    { path: ".codex/AGENTS.md", link: ".claude/CLAUDE.md" },
    { path: ".omp/agent/AGENTS.md", link: ".claude/CLAUDE.md" },
  ]);
});
