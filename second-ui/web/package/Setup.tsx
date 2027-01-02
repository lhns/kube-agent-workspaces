// Ours: the page "My setup", as Paseo's plugin has it (plugin/client/setup): the files for the
// home of every sandbox, and the script.
import { Navigate, useBlocker } from "@tanstack/react-router";
import { ChevronRightIcon } from "lucide-react";
import { useEffect, useRef, useState, type ReactNode } from "react";

import { SettingsPageContainer, SettingsSection } from "../components/settings/settingsLayout";
import { Button } from "../components/ui/button";
import { Switch } from "../components/ui/switch";
import { api } from "./api";
import type { Setup, Workspace } from "./rules/client/api";
import * as model from "./rules/client/setup/model";
import { Notes, RestartAsk, useArrival, useAsked, type Sent } from "./setupOn";
import { Ask, Field, Modal, problem, Text, useAction, useLoad } from "./ui";

// Text that isn't saved stays in this browser until it is saved or thrown away.
const kept = model.drafts(() => localStorage);

// Where the page was left, and where a sandbox's card wants it to open.
let left = "";
export const showScript = () => void (left = "script");

export function SetupPage() {
  // The sandboxes' states are followed; the setup, which can be large, changes by our own doing
  // or in another window.
  const stored = useLoad(api.setup, () => 30000);
  const listed = useLoad(api.workspaces, () => 5000);
  const setup = stored.data;
  const workspaces = listed.data;
  const error = stored.error ?? listed.error;
  const reload = () => {
    stored.reload();
    listed.reload();
  };
  const [view, setView] = useState(() => ({ id: left, key: 0 }));
  const [deleted, setDeleted] = useState<Sent | null>(null);
  // The view whose editor is up: it stays up when its entry gets another name by being saved.
  const [up, setUp] = useState(-1);
  const go = (id: string) => {
    left = id;
    setView((v) => ({ id, key: v.key + 1 }));
    if (id) setDeleted(null);
  };
  // A gateway from before has no such page.
  if ((stored.error as { code?: string } | undefined)?.code === "not_found") return <Navigate to="/settings/general" replace />;
  if (!setup || !workspaces) {
    return (
      <SettingsPageContainer>
        {error ? (
          <div className="flex flex-col items-start gap-3 px-3 sm:px-4">
            <Text tone="danger" data-testid="kaw-error">{problem(error)}</Text>
            <Button size="sm" variant="outline" onClick={reload}>
              Try again
            </Button>
          </div>
        ) : (
          <Text>Loading…</Text>
        )}
      </SettingsPageContainer>
    );
  }
  // A file that is gone, and nothing typed for it: the list.
  const editing = view.id !== "" && (up === view.key || Boolean(kept.get(view.id) || model.draftOf(setup, view.id)));
  if (editing && up !== view.key) setUp(view.key);
  return (
    <SettingsPageContainer>
      <div data-testid="kaw-setup-screen" className="contents">
        {editing ? (
          <Editor
            key={view.key}
            setup={setup}
            workspaces={workspaces}
            id={view.id}
            reload={reload}
            onId={(id) => (left = id)}
            open={go}
            onDeleted={(sent) => {
              go("");
              setDeleted(sent);
            }}
          />
        ) : (
          <List setup={setup} workspaces={workspaces} deleted={deleted} reload={reload} open={go} />
        )}
      </div>
    </SettingsPageContainer>
  );
}

function Rows({ children, testID }: { children: ReactNode; testID?: string }) {
  return (
    <ul className="divide-y overflow-hidden rounded-xl border" data-testid={testID}>
      {children}
    </ul>
  );
}

// A row of a list, which opens what it names.
function Row({ id, title, line, path = false, onOpen }: { id: string; title: string; line?: string; path?: boolean; onOpen(): void }) {
  return (
    <li>
      <button type="button" className="flex w-full items-center gap-3 p-4 text-start hover:bg-accent" data-row={id} onClick={onOpen}>
        <span className="min-w-0 flex-1 space-y-1">
          <span className={`block break-all text-sm ${path ? "font-mono" : ""}`}>{title}</span>
          {line ? <span className="wrap-anywhere block text-muted-foreground text-xs">{line}</span> : null}
        </span>
        <ChevronRightIcon className="size-4 shrink-0 text-muted-foreground" />
      </button>
    </li>
  );
}

function Label({ children }: { children: ReactNode }) {
  return <h3 className="font-semibold text-sm">{children}</h3>;
}

function ArrivalNotes({ arrived, onChange }: { arrived: model.Arrival | null; onChange(): void }) {
  return arrived?.notes.map((note) => <Notes key={note.key} sandbox={note.key} notes={[note]} onChange={onChange} />) ?? null;
}

function List({ setup, workspaces, deleted, reload, open }: {
  setup: Setup;
  workspaces: Workspace[];
  deleted: Sent | null;
  reload(): void;
  open(id: string): void;
}) {
  const { busy, error, run } = useAction();
  const [round, setRound] = useState(0);
  const arrived = useArrival(deleted, workspaces, round, setup.version);
  const on = workspaces.filter((w) => w.useSetup);
  const said = useAsked(setup.script ? on : [], () => 5000);
  const now = Date.now();
  const unsaved = (id: string) => Boolean(kept.get(id));
  // Typed, and its file is no longer in the setup.
  const lost = kept.ids().filter((id) => id.startsWith("file:") && !setup.files.some((f) => `file:${f.path}` === id));
  const rows = [
    ...setup.files.map((f) => ({ id: `file:${f.path}`, title: model.shown(f.path), line: model.fileLine(f, now) })),
    ...lost.map((id) => ({ id, title: model.shown(id.slice(5)), line: "Removed in another window" })),
    ...(["new-file", "new-link"] as const)
      .filter(unsaved)
      .map((id) => ({ id: id as string, title: kept.get(id)?.path.trim() || (id === "new-link" ? "New link" : "New file"), line: "" })),
  ];
  const script = kept.get("script")?.content ?? setup.script?.content ?? "";
  const runs = on.map((w) => model.runView(w, said.get(w.name), now));
  const again = () => setRound((n) => n + 1);
  return (
    <SettingsSection title={model.title} description={model.about} variant="plain">
      <div className="space-y-5 px-3 sm:px-4">
        <Text tone="normal">{model.warning}</Text>
        {arrived ? (
          <div className="space-y-2">
            <Text tone="normal" data-testid="kaw-setup-saved">{arrived.text}</Text>
            <ArrivalNotes arrived={arrived} onChange={again} />
          </div>
        ) : null}
        <div className="space-y-2">
          <Label>Files</Label>
          {setup.files.length ? null : <Text data-testid="kaw-setup-empty">{model.emptyFiles}</Text>}
          {rows.length ? (
            <Rows testID="kaw-setup-files">
              {rows.map((row) => (
                <Row
                  key={row.id}
                  id={row.id}
                  title={row.title}
                  line={[row.line, unsaved(row.id) ? "Not saved" : ""].filter(Boolean).join(" · ")}
                  path={row.title.startsWith("~")}
                  onOpen={() => open(row.id)}
                />
              ))}
            </Rows>
          ) : null}
          <div className="flex flex-wrap gap-2">
            {setup.files.length ? null : (
              <Button
                size="sm"
                // Its words wrap on a phone.
                className="h-auto max-w-full whitespace-normal py-1 sm:h-auto"
                disabled={busy}
                onClick={() =>
                  void run(async () => {
                    try {
                      await model.start(api);
                    } finally {
                      reload();
                    }
                  })
                }
              >
                {model.startLabel}
              </Button>
            )}
            <Button size="sm" variant="outline" onClick={() => open("new-file")}>
              Add file
            </Button>
            <Button size="sm" variant="outline" onClick={() => open("new-link")}>
              Add link
            </Button>
          </div>
          {setup.files.length ? null : <Text>{model.startHint}</Text>}
          {error ? <Text tone="danger">{error}</Text> : null}
        </div>
        <div className="space-y-2">
          <Label>Setup script</Label>
          {setup.script || unsaved("script") ? (
            <Rows>
              <Row
                id="script"
                title={model.scriptName(script)}
                line={[model.scriptLine(script, runs), unsaved("script") ? "Not saved" : ""].filter(Boolean).join(" · ")}
                onOpen={() => open("script")}
              />
            </Rows>
          ) : (
            <>
              <Text>{model.noScript}</Text>
              <Button size="sm" variant="outline" onClick={() => open("script")}>
                Add script
              </Button>
            </>
          )}
        </div>
        {setup.files.length || setup.script ? <Text data-testid="kaw-setup-footer">{model.footer(setup, workspaces)}</Text> : null}
      </div>
    </SettingsSection>
  );
}

const blank = (id: string): model.Draft => ({
  kind: id === "script" ? "script" : id === "new-link" ? "link" : "file",
  path: "",
  content: "",
  executable: false,
});

// What the editor starts with: what was typed and not saved, or what is stored.
function load(setup: Setup, id: string) {
  const there = model.draftOf(setup, id);
  const typed = kept.get(id);
  const stale = typed ? model.stale(setup, typed) : null;
  if (typed && stale === "saved") kept.drop(id);
  const draft = (stale === "saved" ? undefined : typed) ?? there ?? blank(id);
  return { draft, clean: there ?? blank(id), notice: stale === "saved" ? null : stale };
}

// The page of one file, link or the script.
function Editor({ setup, workspaces, id: opened, reload, onId, open, onDeleted }: {
  setup: Setup;
  workspaces: Workspace[];
  id: string;
  reload(): void;
  onId(id: string): void;
  open(id: string): void;
  onDeleted(sent: Sent): void;
}) {
  const [first] = useState(() => load(setup, opened));
  const draft = useRef(first.draft);
  const clean = useRef(first.clean);
  const id = useRef(opened);
  const dirtyNow = useRef(!model.same(first.draft, first.clean));
  const [notice, setNotice] = useState(first.notice);
  const [dirty, setDirty] = useState(dirtyNow.current);
  // The short fields, which other things on the page follow. The content is only in `draft`: a
  // large one isn't drawn again for every key.
  const [path, setPath] = useState(first.draft.path);
  const [executable, setExecutable] = useState(first.draft.executable);
  const [base, setBase] = useState(first.draft.base);
  // What the fields were filled with, and counted up to fill them anew. It stays as it was while
  // typing: a field whose default changes is written again, which is slow with a large text.
  const [filled, setFilled] = useState(0);
  const [initial, setInitial] = useState(first.draft);
  const [failed, setFailed] = useState<{ message: string; field?: "path" | "content" } | null>(null);
  const [sent, setSent] = useState<Sent | null>(null);
  const [asked, setAsked] = useState<"leave" | "delete" | null>(null);
  // Answers whether Paseo, T3 or the browser's back button may leave: true keeps the page.
  const [leaving, setLeaving] = useState<((stay: boolean) => void) | null>(null);
  const [round, setRound] = useState(0);
  const { busy, run } = useAction();
  const arrived = useArrival(sent, workspaces, round, setup.version);
  const kind = draft.current.kind;
  const script = kind === "script";

  const later = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const flush = () => {
    clearTimeout(later.current);
    kept.write(id.current);
  };
  useEffect(() => {
    window.addEventListener("pagehide", flush);
    return () => {
      window.removeEventListener("pagehide", flush);
      flush();
    };
  }, []);
  // Never the browser's own box: a closed tab keeps the text instead of asking.
  useBlocker({
    shouldBlockFn: () => (dirtyNow.current ? new Promise<boolean>((answer) => setLeaving(() => answer)) : false),
    enableBeforeUnload: false,
  });

  const keep = () => {
    const changed = !model.same(draft.current, clean.current);
    clearTimeout(later.current);
    if (changed) {
      kept.set(id.current, draft.current);
      later.current = setTimeout(flush, 500);
    } else kept.drop(id.current);
    dirtyNow.current = changed;
    setDirty(changed);
  };
  const change = (what: Partial<model.Draft>) => {
    draft.current = { ...draft.current, ...what };
    setFailed(null);
    setSent(null);
    keep();
  };
  const thrown = () => {
    clearTimeout(later.current);
    kept.drop(id.current);
    draft.current = clean.current = blank(id.current);
    dirtyNow.current = false;
  };

  const save = () =>
    void run(async () => {
      const typed = draft.current;
      // Told that it changed elsewhere, saving puts this in its place.
      const result = await model.save(api, notice ? model.rebased(setup, typed) : typed, setup.files);
      if (!result.ok) {
        setFailed({ message: result.message, ...(result.field ? { field: result.field } : {}) });
        return;
      }
      kept.drop(id.current);
      const now = result.draft;
      clean.current = { ...now, content: typed.content };
      // More may have been typed while it was saved.
      draft.current = { ...draft.current, ...(now.base ? { base: now.base } : {}) };
      if (!now.base) delete draft.current.base;
      id.current = model.draftId(draft.current);
      onId(id.current);
      setNotice(null);
      setFailed(null);
      setBase(draft.current.base);
      keep();
      reload();
      setSent({ done: "Saved", version: result.saved.version, ...(script ? {} : { path: model.typedPath(now.path) }), at: Date.now() });
    });

  const discard = () => {
    kept.drop(id.current);
    draft.current = model.draftOf(setup, id.current) ?? blank(id.current);
    clean.current = draft.current;
    dirtyNow.current = false;
    setNotice(null);
    setDirty(false);
    setFailed(null);
    setPath(draft.current.path);
    setExecutable(draft.current.executable);
    setBase(draft.current.base);
    setInitial(draft.current);
    setFilled((n) => n + 1);
  };

  const remove = async () => {
    const saved = script
      ? await api.putSetupScript("", base!.version)
      : await api.deleteSetupFile(base!.path, base!.version);
    thrown();
    reload();
    onDeleted({ done: "Deleted", version: saved.version, ...(script ? {} : { path: base!.path }), at: Date.now() });
  };

  const title = script ? "Setup script" : base ? base.path.slice(base.path.lastIndexOf("/") + 1) : kind === "link" ? "New link" : "New file";
  const links = base && kind === "file" ? model.sameTextAt(setup.files, base.path) : [];
  const area = (invalid: boolean) =>
    `w-full rounded-lg border bg-background px-3 py-2 font-mono text-base text-foreground outline-none focus-visible:ring-[3px] focus-visible:ring-ring/24 sm:text-sm ${invalid ? "border-destructive" : "border-input"}`;
  const field = (name: "path" | "content", label: string, value: string, placeholder: string) => (
    <div className="space-y-1.5">
      <Field
        key={filled}
        label={label}
        font="mono"
        data-testid={`kaw-setup-${name}`}
        defaultValue={value}
        placeholder={placeholder}
        aria-invalid={failed?.field === name || undefined}
        autoComplete="off"
        onChange={(e) => {
          if (name === "path") setPath(e.target.value);
          change({ [name]: e.target.value });
        }}
        onKeyDown={(e) => {
          if (e.key === "Enter") save();
        }}
      />
      {failed?.field === name ? <Text tone="danger" data-testid="kaw-setup-refused">{failed.message}</Text> : null}
    </div>
  );

  return (
    <SettingsSection title={title} {...(script ? { description: model.scriptAbout } : {})} variant="plain">
      <div className="flex flex-col items-stretch gap-4 px-3 sm:px-4" data-testid="kaw-setup-editor">
        <Button size="sm" variant="ghost" className="self-start" aria-label="Back to My setup" onClick={() => (dirty ? setAsked("leave") : open(""))}>
          ← My setup
        </Button>
        {notice ? (
          <div className="space-y-2">
            <Text tone="warning" data-testid="kaw-setup-stale">{model.staleText[notice]}</Text>
            <Button size="sm" variant="outline" onClick={discard}>
              Discard my text
            </Button>
          </div>
        ) : null}
        {script ? null : field("path", "Where", initial.path, "~/.npmrc")}
        {kind === "link" ? (
          field("content", "Leads to", initial.content, "~/.claude/CLAUDE.md")
        ) : (
          <div className="space-y-1.5">
            <label className="block font-medium text-sm" htmlFor="kaw-setup-content">
              {script ? "Script" : "Content"}
            </label>
            <textarea
              key={filled}
              id="kaw-setup-content"
              data-testid="kaw-setup-content"
              className={`${area(failed?.field === "content")} block resize-y`}
              // Low enough that Save stays in reach below it, also with a phone's keyboard open.
              style={{ height: "clamp(140px, 34dvh, 360px)" }}
              defaultValue={initial.content}
              autoCapitalize="none"
              autoCorrect="off"
              autoComplete="off"
              spellCheck={false}
              onChange={(e) => change({ content: e.target.value })}
            />
            {failed?.field === "content" ? <Text tone="danger" data-testid="kaw-setup-refused">{failed.message}</Text> : null}
          </div>
        )}
        {!script && model.typedPath(path) === ".gitconfig" ? <Text data-testid="kaw-setup-gitconfig">{model.gitconfigNote}</Text> : null}
        {/* On a phone Save follows the text at once, in reach with the keyboard open. */}
        {kind === "file" ? (
          <div className="max-sm:order-1">
            <ProgramSwitch
              checked={executable}
              onChange={(on) => {
                setExecutable(on);
                change({ executable: on });
              }}
            />
          </div>
        ) : null}
        {links.length ? (
          <div className="space-y-1.5 max-sm:order-1">
            <div className="text-muted-foreground text-sm">The same text is also at</div>
            <Rows testID="kaw-setup-links">
              {links.map((link) => (
                <Row key={link} id={`file:${link}`} title={model.shown(link)} path onOpen={() => open(`file:${link}`)} />
              ))}
            </Rows>
          </div>
        ) : null}
        <div className="flex flex-wrap items-center gap-2">
          <Button size="sm" disabled={busy || !(dirty || notice)} onClick={save}>
            {busy ? "Saving…" : "Save"}
          </Button>
          {base ? (
            <Button size="sm" variant="destructive-outline" disabled={busy} onClick={() => setAsked("delete")}>
              Delete
            </Button>
          ) : null}
          {failed ? (
            <Text tone="danger" data-testid="kaw-setup-not-saved">Not saved</Text>
          ) : arrived ? (
            <p className="min-w-0 text-sm text-success-foreground" data-testid="kaw-setup-saved">
              {arrived.text}
            </p>
          ) : null}
        </div>
        {failed && !failed.field ? <Text tone="danger" data-testid="kaw-setup-refused">{failed.message}</Text> : null}
        <ArrivalNotes arrived={arrived} onChange={() => setRound((n) => n + 1)} />
        {sent && !script && setup.script && model.running(workspaces).length ? (
          <AskScript key={sent.at} version={sent.version} names={model.running(workspaces).map((w) => w.name)} open={open} />
        ) : null}
        {script ? <Below setup={setup} workspaces={workspaces} reload={reload} /> : null}
      </div>
      {asked === "delete" ? (
        <Ask
          title={script ? "Delete the script?" : `Delete ${model.shown(base!.path)}?`}
          action="Delete"
          danger
          onSubmit={remove}
          onClose={() => setAsked(null)}
          onDone={reload}
        >
          <Text tone="normal">
            {script ? "It no longer runs anywhere. What it installed stays." : "It is taken out of your sandboxes, where it is still as you wrote it."}
          </Text>
        </Ask>
      ) : null}
      {asked === "leave" || leaving ? (
        <Leave
          onStay={() => {
            setAsked(null);
            leaving?.(true);
            setLeaving(null);
          }}
          onGo={(throwAway) => {
            setAsked(null);
            if (throwAway) thrown();
            else flush();
            if (leaving) {
              leaving(false);
              setLeaving(null);
            } else open("");
          }}
        />
      ) : null}
    </SettingsSection>
  );
}

function Leave({ onStay, onGo }: { onStay(): void; onGo(throwAway: boolean): void }) {
  return (
    <Modal
      title="Leave without saving?"
      onClose={onStay}
      footer={
        <>
          <Button type="button" variant="outline" onClick={onStay}>
            Keep editing
          </Button>
          <Button type="button" variant="outline" onClick={() => onGo(false)}>
            Keep for later
          </Button>
          <Button type="button" variant="destructive" onClick={() => onGo(true)}>
            Discard
          </Button>
        </>
      }
    >
      <Text tone="normal" data-testid="kaw-setup-leave">
        What you typed isn't saved yet. Kept for later, it is here when you open this again.
      </Text>
    </Modal>
  );
}

function ProgramSwitch({ checked, onChange }: { checked: boolean; onChange(on: boolean): void }) {
  return (
    <div className="flex items-center justify-between gap-3">
      <div className="min-w-0">
        <div className="text-sm">{model.programLabel}</div>
        <Text>{model.programHint}</Text>
      </div>
      <Switch checked={checked} aria-label={model.programLabel} onCheckedChange={(on) => onChange(on === true)} />
    </div>
  );
}

// A script doesn't follow the files: whether it should run again, only the user knows.
function AskScript({ version, names, open }: { version: string; names: string[]; open(id: string): void }) {
  const [said, setSaid] = useState<string[] | null>(null);
  const { busy, run } = useAction();
  const again = () =>
    void run(async () => {
      const answers = await Promise.allSettled(names.map((name) => api.runSetup(name, version)));
      const ran = names.filter((_, i) => answers[i]!.status === "fulfilled");
      const refused = answers.flatMap((a) => (a.status === "rejected" ? [problem(a.reason)] : []));
      setSaid([...(ran.length ? [`The script runs again in ${model.names(ran)}.`] : []), ...refused]);
    });
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border p-4" data-testid="kaw-setup-ask">
      <div className="min-w-0 flex-1 basis-52 space-y-1">
        {said ? (
          said.map((line) => (
            <Text key={line} tone="normal">
              {line}
            </Text>
          ))
        ) : (
          <>
            <Text tone="normal">{model.askScript}</Text>
            <Text>{model.askScriptHint}</Text>
          </>
        )}
      </div>
      {said ? (
        <Button size="sm" variant="outline" onClick={() => open("script")}>
          Show
        </Button>
      ) : (
        <Button size="sm" variant="outline" disabled={busy} onClick={again}>
          {model.runScript}
        </Button>
      )}
    </div>
  );
}

// Below the script: the example, and the last run in each sandbox.
function Below({ setup, workspaces, reload }: { setup: Setup; workspaces: Workspace[]; reload(): void }) {
  const on = workspaces.filter((w) => w.useSetup);
  const [round, setRound] = useState(0);
  const said = useAsked(
    setup.script ? on : [],
    (got) => ([...got.values()].some((s) => s.script?.state === "running") ? 2000 : 5000),
    round,
  );
  return (
    <>
      <div className="space-y-2">
        <Text>{model.exampleAbout}</Text>
        <Output testID="kaw-setup-example" text={model.example} />
        <Text>{model.exampleNote}</Text>
      </div>
      {setup.script && on.length ? (
        <div className="space-y-2" data-testid="kaw-setup-runs">
          <Label>Last run</Label>
          {on.map((w) => (
            <Run
              key={w.name}
              setup={setup}
              view={model.runView(w, said.get(w.name), Date.now())}
              onChange={() => {
                setRound((n) => n + 1);
                reload();
              }}
            />
          ))}
        </div>
      ) : null}
    </>
  );
}

// What a program wrote, or an example: text in monospace, the end of it in view.
function Output({ testID, text }: { testID: string; text: string }) {
  const box = useRef<HTMLPreElement>(null);
  useEffect(() => {
    if (box.current) box.current.scrollTop = box.current.scrollHeight;
  }, [text]);
  return (
    <pre ref={box} className="max-h-56 overflow-y-auto whitespace-pre-wrap break-all rounded-lg bg-muted p-3 font-mono text-xs" data-testid={testID}>
      {text}
    </pre>
  );
}

function Run({ setup, view, onChange }: { setup: Setup; view: model.RunView; onChange(): void }) {
  const { busy, error, run } = useAction();
  const [restarting, setRestarting] = useState(false);
  const color = view.tone ? { success: "text-success-foreground", danger: "text-destructive", warning: "text-warning-foreground" }[view.tone] : "";
  return (
    <div className="space-y-2 rounded-xl border p-4" data-run={view.name}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="min-w-0 flex-1 basis-48 space-y-0.5">
          <div className="wrap-anywhere text-sm">
            <span className="font-semibold">{view.name}</span> {view.word ? <span className={color}>{view.word}</span> : null}
          </div>
          <Text>{view.line}</Text>
        </div>
        {view.button === "run" ? (
          <Button
            size="sm"
            variant="outline"
            disabled={busy}
            onClick={() =>
              void run(async () => {
                try {
                  await api.runSetup(view.name, setup.version);
                } finally {
                  onChange();
                }
              })
            }
          >
            Run again
          </Button>
        ) : null}
        {view.button === "restart" ? (
          <Button size="sm" variant="outline" onClick={() => setRestarting(true)}>
            Restart
          </Button>
        ) : null}
      </div>
      {view.output ? <Output testID={`kaw-setup-output-${view.name}`} text={view.output} /> : null}
      {error ? <Text tone="danger">{error}</Text> : null}
      {restarting ? <RestartAsk name={view.name} onClose={() => setRestarting(false)} /> : null}
    </div>
  );
}
