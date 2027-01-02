// "My setup" (ADR 0046, docs/research/my-files.md): what the page and the switch say and do,
// without React, so that it can be tested and the second interface uses the same (second-ui/web).
import type { Api, KeptFile, SandboxSetup, Setup, SetupFile, SetupSaved, Workspace } from "../api.ts";

// ---- the page's own texts, which both interfaces show ----

export const title = "My setup";
export const about =
  "Your own files, in the home folder of every sandbox where “Use my setup” is on, and a script that installs your programs. New chats and commands use a change within seconds. An open chat keeps what it started with.";
export const warning = "Agents can read all of it. Don't put passwords or tokens here.";
export const emptyFiles = "Nothing here yet. Your sandboxes stay as they are.";
export const startLabel = "Start with instructions for all agents";
export const startHint = "One text for Claude, Codex, OpenCode and Oh My Pi, and a folder for skills. You can change all of it.";
export const noScript = "No script yet.";
export const scriptAbout =
  "Runs in the background in each sandbox: when you change it here, when you turn the setup on there, and when you press Run again. So write it so that it can run twice. It can't ask anything. What it installs stays when you turn the setup off.";
export const exampleAbout =
  "A setting that a program keeps in a file it writes itself goes into the script, as a line that can be repeated. For example, an MCP server of Claude Code:";
export const example = "claude mcp remove -s user docs\nclaude mcp add -s user docs -- docs-server";
export const exampleNote =
  "An MCP server elsewhere also needs its host allowed for the sandbox, and agents can read its login. Variables in ~/.bashrc reach terminals, Claude and Codex, but not every agent. A program in ~/.local/bin reaches all.";
export const gitconfigNote =
  "A name and address here are used for commits in all your sandboxes, also where a Git account is chosen. A project can set its own.";
export const programLabel = "Can be run as a program";
export const programHint = "For your own commands, such as in ~/.local/bin";
export const switchLabel = "Use my setup";
export const switchHint = "Your files and your script";
export const takenOut = "Your files were taken out. What your script installed is still there.";
export const askScript = "Does your script use this file?";
export const askScriptHint = "It only runs again when you say so.";
export const runScript = "Run the script again";
export const keptCopy = (sandbox: string) => `The one from ${sandbox} is kept as a copy.`;

// Monospace, for paths, contents and output.
export const mono = "ui-monospace, SFMono-Regular, Menlo, Consolas, monospace";

// ---- paths ----

export const shown = (path: string) => `~/${path}`;

export const typedPath = (typed: string) => typed.trim().replace(/^~\//, "");

// The gateway decides (internal/setup). This says the same before anything is sent.
export function checkPath(typed: string): string {
  const path = typedPath(typed);
  if (!path) return "Say where it goes, such as ~/.npmrc.";
  const parts = path.split("/");
  if (path.startsWith("/") || path.startsWith("~") || parts.includes("..")) return "Files can only be in the home folder. Start the path with ~/.";
  if (parts.includes("") || parts.includes(".") || /[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]/u.test(path)) return "This isn't a file name.";
  if (new TextEncoder().encode(path).length > 200) return "This path is too long: use at most 200 bytes.";
  const first = path.normalize("NFKC").toLowerCase().split("/")[0]!;
  if ([".paseo", ".t3", ".kaw"].includes(first)) return `~/${first} belongs to the platform, so it can't be part of your setup.`;
  return "";
}

// Why a file or link can't be at that path beside the others. `own`: where it is now.
export function checkPlace(path: string, files: readonly SetupFile[], own: string | undefined): string {
  const others = files.filter((f) => f.path !== own);
  if (others.some((f) => f.path === path)) return `Your setup already has ~/${path}.`;
  const above = others.find((f) => path.startsWith(`${f.path}/`));
  if (above) return `~/${above.path} is a ${above.link ? "link" : "file"} here, so nothing can be put below it.`;
  if (others.some((f) => f.path.startsWith(`${path}/`))) return `Your setup has files below ~/${path}, so it can't be a file or a link.`;
  return "";
}

// ---- words ----

export function names(list: readonly string[]): string {
  return list.length < 2 ? (list[0] ?? "") : `${list.slice(0, -1).join(", ")} and ${list.at(-1)}`;
}

const count = (n: number, what: string) => `${n} ${what}${n === 1 ? "" : "s"}`;

export function lines(content: string): string {
  if (!content) return "Empty";
  let n = 1;
  for (let i = content.indexOf("\n"); i >= 0 && i < content.length - 1; i = content.indexOf("\n", i + 1)) n++;
  return count(n, "line");
}

const months = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];

// "today", "28 December", and the year where it is another one. In the browser's own zone.
export function dayText(iso: string, now: number): string {
  const at = new Date(iso);
  if (Number.isNaN(at.getTime())) return "";
  const today = new Date(now);
  if (at.toDateString() === today.toDateString()) return "today";
  return `${at.getDate()} ${months[at.getMonth()]}${at.getFullYear() === today.getFullYear() ? "" : ` ${at.getFullYear()}`}`;
}

function timeText(iso: string, now: number): string {
  const day = dayText(iso, now);
  if (!day) return "";
  const at = new Date(iso);
  const two = (n: number) => String(n).padStart(2, "0");
  return `${day === "today" ? "Today" : day} ${two(at.getHours())}:${two(at.getMinutes())}`;
}

export function duration(seconds: number): string {
  if (seconds < 60) return count(Math.max(1, Math.round(seconds)), "second");
  if (seconds < 3600) return count(Math.floor(seconds / 60), "minute");
  return count(Math.floor(seconds / 3600), "hour");
}

const kb = (bytes: number) => (bytes > 0 ? `${Math.max(1, Math.round(bytes / 1000))} KB` : "0 KB");

// The second line of a file in the list.
export function fileLine(file: SetupFile, now: number): string {
  if (file.link !== undefined) return `The same as ~/${file.link}`;
  const changed = file.changedAt ? dayText(file.changedAt, now) : "";
  return [lines(file.content ?? ""), changed && `changed ${changed}`].filter(Boolean).join(" · ");
}

// The links that lead to this file, by path.
export const sameTextAt = (files: readonly SetupFile[], path: string) => files.filter((f) => f.link === path).map((f) => f.path);

// What the script's card in the list is called: its first line that does something.
export function scriptName(content: string): string {
  const line = /^[ \t]*([^#\s].*)$/m.exec(content)?.[1] ?? "Setup script";
  return line.length > 80 ? `${line.slice(0, 80)}…` : line;
}

// "9 KB of 900 KB used.", after where it is on.
export function footer(setup: Pick<Setup, "size" | "limit">, workspaces: readonly Pick<Workspace, "name" | "useSetup">[]): string {
  const on = workspaces.filter((w) => w.useSetup).map((w) => w.name);
  const off = workspaces.filter((w) => w.useSetup === false).map((w) => w.name);
  const used = setup.size > 100 ? kb(setup.size) : "0 KB";
  return [on.length ? `On in ${names(on)}.` : "", off.length ? `Off in ${names(off)}.` : "", `${used} of ${kb(setup.limit)} used.`].filter(Boolean).join(" ");
}

// ---- what a sandbox's answer means ----

// A sentence with paths in it, which are set in monospace. Nothing of it is ever markup.
export type Part = string | { path: string };

export type Act =
  | { kind: "use" | "remove"; path: string; seen: string }
  | { kind: "list" | "script" | "run" | "disk" | "restart" };

export interface Note {
  key: string;
  parts: Part[];
  sub?: string;
  button?: { label: string; act: Act };
}

export const text = (note: Note) => note.parts.map((p) => (typeof p === "string" ? p : shown(p.path))).join("");

// What is said of one path that isn't as the setup says. `on`: the switch.
export function keptNote(sandbox: string, { path, why, seen }: KeptFile, on: boolean): Note {
  const at = { path };
  const key = `kept:${path}`;
  const use = (label: "Use mine" | "Remove") => ({ label, act: { kind: label === "Remove" ? ("remove" as const) : ("use" as const), path, seen } });
  if (why === "blocked") return { key, parts: [at, ` can't be put into ${sandbox}, because something else is there.`] };
  if (!on) return { key, parts: [at, ` was changed in ${sandbox}, so it is still there.`], sub: keptCopy(sandbox), button: use("Remove") };
  const sub = `If you use yours, the one from ${sandbox} is kept as a copy.`;
  if (why === "there") return { key, parts: [`${sandbox} already had its own `, at, ", so yours isn't used there."], sub, button: use("Use mine") };
  if (why === "deleted") return { key, parts: [at, ` was deleted in ${sandbox}, so it stays away.`], button: use("Use mine") };
  return { key, parts: [at, ` was changed in ${sandbox}, so it stays as it is there.`], sub, button: use("Use mine") };
}

// More than two are one line.
export function keptNotes(sandbox: string, kept: readonly KeptFile[], on: boolean): Note[] {
  if (kept.length <= 2) return kept.map((k) => keptNote(sandbox, k, on));
  return [{ key: "kept", parts: [`${kept.length} files stay as they are in ${sandbox}.`], button: { label: "Show", act: { kind: "list" } } }];
}

const needsMemory = (sandbox: string) => `Your setup script needed more memory than ${sandbox} has.`;
const restarted = (sandbox: string) => `${sandbox} restarted while your setup script ran.`;

export const problemText = {
  restart: (sandbox: string) => `${sandbox} gets your setup after a restart.`,
  image: (sandbox: string) => `The image of ${sandbox} is too old for this. Ask your administrator to update it.`,
  silent: (sandbox: string) => `${sandbox} doesn't answer right now, so nothing was changed. Try again in a moment.`,
  stopped: (sandbox: string) => `${sandbox} is stopped. It gets your setup when it starts.`,
};

type Sandbox = Pick<Workspace, "name" | "useSetup" | "setup" | "powerState" | "phase">;

// Whether it is worth asking the sandbox itself. One with the switch off may still have files.
export const asks = (w: Sandbox) => w.useSetup !== undefined && !w.setup && w.powerState === "On" && w.phase === "Running";

// Below the switch on a sandbox's card: only what needs attention. `something`: there are files
// or a script, without which nothing is missing anywhere. `said`: undefined while it isn't known.
export function cardNotes(w: Sandbox, said: SandboxSetup | undefined, something: boolean): Note[] {
  const { name } = w;
  const on = w.useSetup === true;
  if (w.useSetup === undefined) return [];
  const one = (key: string, sentence: string, button?: Note["button"]): Note[] => [{ key, parts: [sentence], ...(button ? { button } : {}) }];
  const restart = { label: "Restart", act: { kind: "restart" as const } };
  const problem = w.setup ?? said?.problem;
  if (problem) {
    if (!on || !something) return [];
    return problem === "restart" ? one("restart", problemText.restart(name), restart) : one("image", problemText.image(name));
  }
  if (w.powerState !== "On") return on && something ? one("stopped", problemText.stopped(name)) : [];
  if (w.phase !== "Running" || !said) return [];
  if (!said.answered) return on && something ? one("silent", problemText.silent(name)) : [];
  const notes: Note[] = [];
  if (said.full) notes.push({ key: "full", parts: [`The disk of ${name} is full, so not all of your files are there.`], button: { label: "Add disk space", act: { kind: "disk" } } });
  notes.push(...keptNotes(name, said.kept, on));
  const run = said.script;
  if (on && run) {
    const show = { label: "Show", act: { kind: "script" as const } };
    if (run.state === "failed") notes.push({ key: "failed", parts: [`Your setup script failed in ${name}.`], button: show });
    if (run.state === "killed") notes.push({ key: "killed", parts: [needsMemory(name)], button: show });
    if (run.state === "interrupted") notes.push({ key: "interrupted", parts: [restarted(name)], button: { label: "Run again", act: { kind: "run" } } });
    if (run.state === "running") notes.push({ key: "running", parts: [`Your setup script has been running in ${name} for ${duration(run.seconds)}.`], button: show });
  }
  return notes;
}

// Said once, in place of the switch's hint: just switched off here, with a script. A stopped
// sandbox still has the files.
export const saysTakenOut = (w: Sandbox, switchedOffHere: boolean, script: boolean) =>
  w.useSetup === false && switchedOffHere && script && w.powerState === "On" && w.phase === "Running";

// One sandbox on the script's page.
export interface RunView {
  name: string;
  // "Done", "Failed", "Running"; absent where there is no run to show.
  word?: string;
  tone?: "success" | "danger" | "warning";
  line: string;
  output?: string;
  button?: "run" | "restart";
}

const words = {
  done: ["Done", "success"],
  failed: ["Failed", "danger"],
  killed: ["Failed", "danger"],
  interrupted: ["Interrupted", "warning"],
  running: ["Running", "warning"],
} as const;

export function runView(w: Sandbox, said: SandboxSetup | undefined, now: number): RunView {
  const { name } = w;
  const problem = w.setup ?? said?.problem;
  if (problem === "restart") return { name, line: problemText.restart(name), button: "restart" };
  if (problem === "image") return { name, line: problemText.image(name) };
  if (w.powerState !== "On") return { name, line: problemText.stopped(name) };
  if (w.phase !== "Running") return { name, line: `${name} isn't running yet.` };
  if (!said) return { name, line: "Asking…" };
  if (!said.answered) return { name, line: problemText.silent(name) };
  const run = said.script;
  if (!run) return { name, line: "The script hasn't run here yet.", button: "run" };
  const [word, tone] = words[run.state];
  const at = run.since ? timeText(run.since, now) : "";
  const took =
    run.state === "running" ? `running for ${duration(run.seconds)}` : run.state === "done" ? `took ${duration(run.seconds)}` : run.state === "interrupted" ? "" : `after ${duration(run.seconds)}`;
  let line = [at, took].filter(Boolean).join(", ");
  line = line.charAt(0).toUpperCase() + line.slice(1);
  if (run.state === "killed") line += `. It needed more memory than ${name} has.`;
  if (run.state === "interrupted") line += `${line ? ". " : ""}${restarted(name)}`;
  return { name, word, tone, line, output: run.output, button: "run" };
}

// The second line of the script's card in the list.
export function scriptLine(content: string, runs: readonly RunView[]): string {
  const by = new Map<string, string[]>();
  for (const run of runs) if (run.word) by.set(run.word, [...(by.get(run.word) ?? []), run.name]);
  const said = [...by].map(([word, who], i) => `${i ? word.toLowerCase() : word} in ${names(who)}`).join(", ");
  return [lines(content), said].filter(Boolean).join(" · ");
}

// ---- after saving: where it has arrived ----

// How long a sandbox has before it is said that it hasn't got the change.
export const ARRIVES_WITHIN = 10_000;
// And for how long it is still asked.
export const ASKED_FOR = 60_000;

export interface Arrival {
  // "Saved, and in blog and notes".
  text: string;
  notes: Note[];
  // Someone is still to be asked.
  waiting: boolean;
}

export const running = <W extends Sandbox>(workspaces: readonly W[]) => workspaces.filter((w) => w.useSetup && w.powerState === "On" && w.phase === "Running");

// Only a sandbox that says it applied this version has it; a stopped one gets it when it starts.
export function arrival(
  done: "Saved" | "Deleted",
  workspaces: readonly Sandbox[],
  said: ReadonlyMap<string, SandboxSetup>,
  { version, path }: { version: string; path?: string },
  elapsed: number,
): Arrival {
  const there: string[] = [];
  const late: string[] = [];
  const notes: Note[] = [];
  let waiting = false;
  for (const w of running(workspaces)) {
    const answer = said.get(w.name);
    const problem = w.setup ?? answer?.problem;
    if (problem) {
      notes.push({ key: w.name, parts: [problemText[problem](w.name)] });
    } else if (answer?.answered && answer.version === version) {
      const kept = answer.kept.find((k) => k.path === path);
      if (kept) notes.push({ ...keptNote(w.name, kept, true), key: w.name });
      else there.push(w.name);
    } else if (elapsed < ARRIVES_WITHIN) {
      waiting = true;
    } else {
      waiting ||= elapsed < ASKED_FOR;
      if (answer && !answer.answered) notes.push({ key: w.name, parts: [problemText.silent(w.name)] });
      else late.push(w.name);
    }
  }
  if (late.length) notes.push({ key: "late", parts: [`It hasn't arrived in ${names(late)} yet.`] });
  const where = there.length ? `, and ${done === "Deleted" ? "gone from" : "in"} ${names(there)}` : "";
  return { text: done + where, notes, waiting };
}

// ---- what is typed ----

// What is on an editor's page. `base`: the entry it was made of; without one it is new.
export interface Draft {
  kind: "file" | "link" | "script";
  path: string;
  // The content, or where a link leads.
  content: string;
  executable: boolean;
  base?: { path: string; version: string };
}

export const draftId = (d: Pick<Draft, "kind" | "base">) => (d.kind === "script" ? "script" : d.base ? `file:${d.base.path}` : `new-${d.kind}`);

export function draftOf(setup: Setup, id: string): Draft | undefined {
  if (id === "script") return { kind: "script", path: "", content: setup.script?.content ?? "", executable: false, ...(setup.script ? { base: { path: "", version: setup.script.version } } : {}) };
  if (id === "new-file" || id === "new-link") return { kind: id === "new-link" ? "link" : "file", path: "", content: "", executable: false };
  const file = setup.files.find((f) => `file:${f.path}` === id);
  if (!file) return undefined;
  const base = { path: file.path, version: file.version };
  return file.link !== undefined
    ? { kind: "link", path: shown(file.path), content: shown(file.link), executable: false, base }
    : { kind: "file", path: shown(file.path), content: file.content ?? "", executable: Boolean(file.executable), base };
}

// Whether two drafts would store the same.
export function same(a: Draft, b: Draft): boolean {
  const norm = (d: Draft) => (d.kind === "link" ? typedPath(d.content) : d.content);
  return typedPath(a.path) === typedPath(b.path) && norm(a) === norm(b) && a.executable === b.executable;
}

interface Kept {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
  removeItem(key: string): void;
}

// Text that isn't saved stays in this browser until it is saved or thrown away: over other pages,
// a reload and a closed tab. A store that is full or refused keeps it while the app runs.
export function drafts(store: () => Kept | undefined) {
  const memory = new Map<string, Draft | null>();
  const key = (id: string) => `kaw-setup-draft:${id}`;
  // Which there are, for the list.
  const LIST = "kaw-setup-drafts";
  const listed = (): string[] => {
    try {
      const read: unknown = JSON.parse(store()?.getItem(LIST) ?? "[]");
      return Array.isArray(read) ? read.filter((id): id is string => typeof id === "string") : [];
    } catch {
      return [];
    }
  };
  const list = (id: string, there: boolean) => {
    const others = listed().filter((other) => other !== id);
    store()?.setItem(LIST, JSON.stringify(there ? [...others, id] : others));
  };
  return {
    ids(): string[] {
      const all = new Set([...listed(), ...memory.keys()]);
      return [...all].filter((id) => this.get(id));
    },
    get(id: string): Draft | undefined {
      const held = memory.get(id);
      if (held !== undefined) return held ?? undefined;
      try {
        const read = JSON.parse(store()?.getItem(key(id)) ?? "null") as Draft | null;
        return read && typeof read.content === "string" && typeof read.path === "string" ? read : undefined;
      } catch {
        return undefined;
      }
    },
    // In memory at once; `write` puts it into the store, which for a large text isn't for every key.
    set(id: string, draft: Draft): void {
      memory.set(id, draft);
    },
    write(id: string): void {
      const draft = memory.get(id);
      if (!draft) return;
      try {
        store()?.setItem(key(id), JSON.stringify(draft));
        list(id, true);
      } catch {
        // Then only this tab has it.
      }
    },
    drop(id: string): void {
      memory.set(id, null);
      try {
        store()?.removeItem(key(id));
        list(id, false);
      } catch {
        // Nothing to remove.
      }
    },
  };
}

export type Drafts = ReturnType<typeof drafts>;

// ---- saving ----

export type Saved =
  | { ok: true; saved: SetupSaved; draft: Draft }
  // `field`: which one is at fault. `current`: after "changed in another window", what is there.
  | { ok: false; message: string; field?: "path" | "content"; current?: Setup };

const sentence = (error: unknown) => (error instanceof Error ? error.message : "Something went wrong here. Try again.");

// The entry as the setup has it now, if it holds what the draft does.
function stored(setup: Setup, draft: Draft): Draft | undefined {
  const there = draftOf(setup, draft.kind === "script" ? "script" : `file:${typedPath(draft.path)}`);
  return there && there.base && there.kind === draft.kind && same(there, draft) ? there : undefined;
}

export async function save(api: Pick<Api, "putSetupFile" | "putSetupScript" | "setup">, draft: Draft, files: readonly SetupFile[]): Promise<Saved> {
  const path = typedPath(draft.path);
  if (draft.kind !== "script") {
    const wrong = checkPath(draft.path) || checkPlace(path, files, draft.base?.path);
    if (wrong) return { ok: false, message: wrong, field: "path" };
    if (draft.kind === "link") {
      const target = checkPath(draft.content) || (typedPath(draft.content) === path ? "A link can't lead to itself." : "");
      if (target) return { ok: false, message: target, field: "content" };
    }
  }
  try {
    const saved =
      draft.kind === "script"
        ? await api.putSetupScript(draft.content, draft.base?.version)
        : await api.putSetupFile({
            path,
            ...(draft.base ? { version: draft.base.version, ...(draft.base.path === path ? {} : { from: draft.base.path }) } : {}),
            ...(draft.kind === "link" ? { link: typedPath(draft.content) } : { content: draft.content, executable: draft.executable }),
          });
    const version = draft.kind === "script" ? saved.script?.version : saved.file?.version;
    const next: Draft = { ...draft, ...(draft.kind === "script" ? {} : { path: shown(path) }) };
    if (version) next.base = { path: draft.kind === "script" ? "" : path, version };
    else delete next.base;
    return { ok: true, saved, draft: next };
  } catch (error) {
    const { code, field } = error as { code?: string; field?: string };
    const named = field === "path" || field === "link" ? ("path" as const) : field === "content" ? ("content" as const) : undefined;
    const at = field === "link" ? ("content" as const) : named;
    if (code !== "conflict") return { ok: false, message: sentence(error), ...(at ? { field: at } : {}) };
    const current = await api.setup().catch(() => undefined);
    // A save whose answer was lost is refused the second time, and is there.
    const there = current && stored(current, draft);
    if (current && there?.base) {
      const now = { path: draft.kind === "script" ? "" : path, version: there.base.version };
      return { ok: true, saved: { version: current.version, size: current.size }, draft: { ...draft, base: now } };
    }
    return { ok: false, message: sentence(error), ...(at ? { field: at } : {}), ...(current ? { current } : {}) };
  }
}

// What a kept draft needs saying: its entry was changed or removed since. What is saved already
// is no draft any more.
export function stale(setup: Setup, draft: Draft): "saved" | "changed" | "gone" | null {
  if (stored(setup, draft)) return "saved";
  if (!draft.base) return null;
  const now = draftOf(setup, draft.kind === "script" ? "script" : `file:${draft.base.path}`);
  if (!now?.base) return "gone";
  return now.base.version === draft.base.version ? null : "changed";
}

export const staleText = {
  changed: "This was changed in another window since you started. Your text is still here; saving puts it in place of that one.",
  gone: "This was removed in another window since you started. Your text is still here; saving adds it again.",
};

// The draft as it is saved over what is there now.
export function rebased(setup: Setup, draft: Draft): Draft {
  const now = draftOf(setup, draft.kind === "script" ? "script" : `file:${draft.base?.path}`);
  const next = { ...draft };
  if (now?.base) next.base = now.base;
  else delete next.base;
  return next;
}

// "Start with instructions for all agents": one text, and links to it where the other agents
// look (docs/user-api.md). What is there already stays.
export async function start(api: Pick<Api, "putSetupFile" | "setup">): Promise<SetupSaved | undefined> {
  const setup = await api.setup();
  const entries = [
    { path: ".claude/CLAUDE.md", content: setup.example },
    { path: ".codex/AGENTS.md", link: ".claude/CLAUDE.md" },
    { path: ".omp/agent/AGENTS.md", link: ".claude/CLAUDE.md" },
    { path: ".agents/skills", link: ".claude/skills" },
  ];
  let last: SetupSaved | undefined;
  for (const entry of entries) {
    if (checkPlace(entry.path, setup.files, undefined)) continue;
    last = await api.putSetupFile(entry);
  }
  return last;
}
