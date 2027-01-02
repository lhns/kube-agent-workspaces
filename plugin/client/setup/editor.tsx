// The page of one file, link or the script. What is typed stays until it is saved or thrown away.
import { Modal, ScrollView, SettingsCard, SettingsSwitch, TextInput } from "@getpaseo/plugin/client/ui";
import { useEffect, useRef, useState } from "react";
import { Text, useWindowDimensions, View, type ScrollView as NativeScroll, type TextInputProps } from "react-native";
import type { Setup, Workspace } from "../api";
import { Button, inputStyle, Note, useAction, type Theme } from "../controls";
import { api } from "../data";
import { Dialog } from "../dialogs";
import { kept, useArrival, useAsked, useSetupRefresh, type Sent } from "./data";
import * as model from "./model";
import { monoProps, Notes, RestartDialog, Row } from "./notes";

declare const window: {
  addEventListener(type: "pagehide", listener: () => void): void;
  removeEventListener(type: "pagehide", listener: () => void): void;
};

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

// Our Paseo's (patches/paseo/0036): it asks before its own menu or Back leaves unsaved text.
export type RegisterBeforeLeave = (
  guard: { isDirty(): boolean; confirmDiscard(): Promise<boolean>; subscribeDirty(listener: () => void): () => void } | null,
) => void;

export function Editor({
  theme,
  leaveGuard,
  setup,
  workspaces,
  id: opened,
  onId,
  open,
  onDeleted,
}: {
  theme: Theme;
  leaveGuard: RegisterBeforeLeave | undefined;
  setup: Setup;
  workspaces: Workspace[];
  id: string;
  // The entry got another name, by being saved.
  onId(id: string): void;
  open(id: string): void;
  onDeleted(sent: Sent): void;
}) {
  const [first] = useState(() => load(setup, opened));
  const draft = useRef(first.draft);
  const clean = useRef(first.clean);
  const id = useRef(opened);
  const [notice, setNotice] = useState(first.notice);
  const [dirty, setDirtyState] = useState(() => !model.same(first.draft, first.clean));
  // Also for Paseo's guard, which asks outside a render.
  const dirtyNow = useRef(dirty);
  const listeners = useRef(new Set<() => void>());
  const setDirty = (value: boolean) => {
    dirtyNow.current = value;
    setDirtyState(value);
    for (const changed of listeners.current) changed();
  };
  // Set while Paseo waits to hear whether it may leave.
  const [leaving, setLeaving] = useState<((go: boolean) => void) | null>(null);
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
  const { busy, run } = useAction();
  const refresh = useSetupRefresh();
  const arrived = useArrival(sent, workspaces, setup.version);
  const { height, width } = useWindowDimensions();
  const narrow = width < 768;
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

  useEffect(() => {
    leaveGuard?.({
      isDirty: () => dirtyNow.current,
      confirmDiscard: () => new Promise((answer) => setLeaving(() => answer)),
      subscribeDirty: (changed) => {
        listeners.current.add(changed);
        return () => void listeners.current.delete(changed);
      },
    });
    return () => leaveGuard?.(null);
  }, [leaveGuard]);
  // Answers the question, by whom it was asked: Paseo's guard, or our own Back.
  const leave = (how: "stay" | "keep" | "discard") => {
    setAsked(null);
    setLeaving(null);
    if (how === "stay") return leaving?.(false);
    if (how === "discard") {
      clearTimeout(later.current);
      kept.drop(id.current);
      draft.current = clean.current = blank(id.current);
      setDirty(false);
    } else flush();
    if (leaving) leaving(true);
    else open("");
  };

  const keep = () => {
    const changed = !model.same(draft.current, clean.current);
    if (changed) kept.set(id.current, draft.current);
    else kept.drop(id.current);
    clearTimeout(later.current);
    if (changed) later.current = setTimeout(flush, 500);
    setDirty(changed);
  };
  const change = (what: Partial<model.Draft>) => {
    draft.current = { ...draft.current, ...what };
    setFailed(null);
    setSent(null);
    keep();
  };

  const save = () =>
    run(async () => {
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
      await refresh();
      keep();
      setSent({ done: "Saved", version: result.saved.version, ...(script ? {} : { path: model.typedPath(now.path) }), at: Date.now() });
    });

  const discard = () => {
    kept.drop(id.current);
    draft.current = model.draftOf(setup, id.current) ?? blank(id.current);
    clean.current = draft.current;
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
    kept.drop(id.current);
    draft.current = clean.current = blank(id.current);
    await refresh();
    onDeleted({ done: "Deleted", version: saved.version, ...(script ? {} : { path: base!.path }), at: Date.now() });
  };

  const title = script ? "Setup script" : base ? base.path.slice(base.path.lastIndexOf("/") + 1) : kind === "link" ? "New link" : "New file";
  const links = base && kind === "file" ? model.sameTextAt(setup.files, base.path) : [];
  const muted = { color: theme.colors.foregroundMuted, fontSize: theme.fontSize?.base ?? 14 };
  // Low enough that Save stays in reach below it, also with a phone's keyboard open.
  const tall = Math.round(Math.max(140, Math.min(360, height * 0.34)));
  const text: TextInputProps & { spellCheck: boolean } = {
    autoCapitalize: "none",
    autoCorrect: false,
    autoComplete: "off",
    spellCheck: false,
    placeholderTextColor: theme.colors.foregroundMuted,
  };
  const field = (name: "path" | "content", label: string, value: string, placeholder: string) => (
    <View style={{ gap: 8 }}>
      <Text style={muted}>{label}</Text>
      <TextInput
        {...text}
        key={filled}
        {...monoProps}
        testID={`kaw-setup-${name}`}
        accessibilityLabel={label}
        defaultValue={value}
        placeholder={placeholder}
        onChangeText={(typed) => {
          if (name === "path") setPath(typed);
          change({ [name]: typed });
        }}
        onSubmitEditing={save}
        style={[inputStyle(theme), { fontFamily: model.mono }, failed?.field === name ? { borderColor: theme.colors.statusDanger } : null]}
      />
      {failed?.field === name ? (
        <Note theme={theme} tone="danger" testID="kaw-setup-refused">
          {failed.message}
        </Note>
      ) : null}
    </View>
  );

  // The switch and the links.
  const options = (
    <>
      {kind === "file" ? (
        <SettingsCard>
          <SettingsSwitch
            testID="kaw-setup-executable"
            label={model.programLabel}
            hint={model.programHint}
            value={executable}
            onValueChange={(on) => {
              setExecutable(on);
              change({ executable: on });
            }}
          />
        </SettingsCard>
      ) : null}
      {links.length ? (
        <View style={{ gap: 8 }}>
          <Text style={muted}>The same text is also at</Text>
          <SettingsCard testID="kaw-setup-links">
            {links.map((link, i) => (
              <Row key={link} theme={theme} testID={`kaw-setup-row-file:${link}`} title={model.shown(link)} path first={i === 0} onPress={() => open(`file:${link}`)} />
            ))}
          </SettingsCard>
        </View>
      ) : null}
    </>
  );

  return (
    <View style={{ gap: 16 }} testID="kaw-setup-editor">
      <View style={{ alignItems: "flex-start" }}>
        <Button testID="kaw-setup-back" label="← My setup" accessibilityLabel="Back to My setup" onPress={() => (dirty ? setAsked("leave") : open(""))} />
      </View>
      <View style={{ gap: 4 }}>
        <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.lg ?? 16, fontWeight: "600" }}>{title}</Text>
        {script ? <Note theme={theme}>{model.scriptAbout}</Note> : null}
      </View>
      {notice ? (
        <View style={{ gap: 8, alignItems: "flex-start" }}>
          <Note theme={theme} tone="warning" testID="kaw-setup-stale">
            {model.staleText[notice]}
          </Note>
          <Button testID="kaw-setup-discard" label="Discard my text" onPress={discard} />
        </View>
      ) : null}
      {script ? null : field("path", "Where", initial.path, "~/.npmrc")}
      {kind === "link" ? (
        field("content", "Leads to", initial.content, "~/.claude/CLAUDE.md")
      ) : (
        <View style={{ gap: 8 }}>
          <Text style={muted}>{script ? "Script" : "Content"}</Text>
          <TextInput
            {...text}
            {...monoProps}
            key={filled}
            testID="kaw-setup-content"
            accessibilityLabel={script ? "Script" : "Content"}
            multiline
            defaultValue={initial.content}
            onChangeText={(content) => change({ content })}
            style={[inputStyle(theme), { height: tall, paddingVertical: 10, fontFamily: model.mono, textAlignVertical: "top" }, { resize: "vertical" } as object]}
          />
          {failed?.field === "content" ? (
            <Note theme={theme} tone="danger" testID="kaw-setup-refused">
              {failed.message}
            </Note>
          ) : null}
        </View>
      )}
      {!script && model.typedPath(path) === ".gitconfig" ? (
        <Note theme={theme} testID="kaw-setup-gitconfig">
          {model.gitconfigNote}
        </Note>
      ) : null}
      {/* On a phone Save follows the text at once, in reach with the keyboard open. */}
      {narrow ? null : options}
      <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 8 }}>
        <Button testID="kaw-setup-save" kind="primary" label={busy ? "Saving…" : "Save"} disabled={busy || !(dirty || notice)} onPress={save} />
        {base ? <Button testID="kaw-setup-delete" kind="remove" label="Delete" disabled={busy} onPress={() => setAsked("delete")} /> : null}
        {failed ? (
          <Note theme={theme} tone="danger" testID="kaw-setup-not-saved">
            Not saved
          </Note>
        ) : arrived ? (
          <Text testID="kaw-setup-saved" style={{ color: theme.colors.statusSuccess, fontSize: theme.fontSize?.base ?? 14, flexShrink: 1 }}>
            {arrived.text}
          </Text>
        ) : null}
      </View>
      {failed && !failed.field ? (
        <Note theme={theme} tone="danger" testID="kaw-setup-refused">
          {failed.message}
        </Note>
      ) : null}
      {arrived?.notes.map((note) => <Notes key={note.key} theme={theme} sandbox={note.key} notes={[note]} onAct={() => {}} />)}
      {narrow ? options : null}
      {sent && !script && setup.script && model.running(workspaces).length ? (
        <AskScript key={sent.at} theme={theme} version={sent.version} names={model.running(workspaces).map((w) => w.name)} open={open} />
      ) : null}
      {script ? <Below theme={theme} setup={setup} workspaces={workspaces} /> : null}
      {asked === "delete" ? (
        <Dialog
          theme={theme}
          title={script ? "Delete the script?" : `Delete ${model.shown(base!.path)}?`}
          action="Delete"
          kind="danger"
          onSubmit={remove}
          onClose={() => setAsked(null)}
        >
          <Note theme={theme} tone="normal">
            {script
              ? "It no longer runs anywhere. What it installed stays."
              : "It is taken out of your sandboxes, where it is still as you wrote it."}
          </Note>
        </Dialog>
      ) : null}
      {asked === "leave" || leaving ? (
        <Modal title="Leave without saving?" open onOpenChange={(shown) => !shown && leave("stay")}>
          <Modal.Content>
            <Note theme={theme} tone="normal" testID="kaw-setup-leave">
              What you typed isn't saved yet. Kept for later, it is here when you open this again.
            </Note>
            <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
              <Button wide testID="kaw-setup-stay" label="Keep editing" onPress={() => leave("stay")} />
              <Button wide testID="kaw-setup-later" label="Keep for later" onPress={() => leave("keep")} />
              <Button wide testID="kaw-setup-throw" kind="danger" label="Discard" onPress={() => leave("discard")} />
            </View>
          </Modal.Content>
        </Modal>
      ) : null}
    </View>
  );
}

// A script doesn't follow the files: whether it should run again, only the user knows.
function AskScript({ theme, version, names, open }: { theme: Theme; version: string; names: string[]; open(id: string): void }) {
  const [said, setSaid] = useState<string[] | null>(null);
  const { busy, run } = useAction();
  const refresh = useSetupRefresh();
  const again = () =>
    run(async () => {
      const answers = await Promise.allSettled(names.map((name) => api.runSetup(name, version)));
      const ran = names.filter((_, i) => answers[i]!.status === "fulfilled");
      const refused = answers.flatMap((a) => (a.status === "rejected" ? [(a.reason as Error).message] : []));
      setSaid([...(ran.length ? [`The script runs again in ${model.names(ran)}.`] : []), ...refused]);
      await refresh();
    });
  return (
    <SettingsCard testID="kaw-setup-ask">
      <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 8, padding: 16 }}>
        <View style={{ flexGrow: 1, flexShrink: 1, flexBasis: 220, gap: 4 }}>
          {said ? (
            said.map((line) => (
              <Note key={line} theme={theme} tone="normal">
                {line}
              </Note>
            ))
          ) : (
            <>
              <Note theme={theme} tone="normal">
                {model.askScript}
              </Note>
              <Note theme={theme}>{model.askScriptHint}</Note>
            </>
          )}
        </View>
        {said ? (
          <Button testID="kaw-setup-show-runs" label="Show" onPress={() => open("script")} />
        ) : (
          <Button testID="kaw-setup-run-script" label={model.runScript} disabled={busy} onPress={again} />
        )}
      </View>
    </SettingsCard>
  );
}

// Below the script: the example, and the last run in each sandbox.
function Below({ theme, setup, workspaces }: { theme: Theme; setup: Setup; workspaces: Workspace[] }) {
  const on = workspaces.filter((w) => w.useSetup);
  const said = useAsked(setup.script ? on : [], (answer) => (answer?.script?.state === "running" ? 2000 : 5000));
  return (
    <>
      <View style={{ gap: 8 }}>
        <Note theme={theme}>{model.exampleAbout}</Note>
        <Output theme={theme} testID="kaw-setup-example" text={model.example} />
        <Note theme={theme}>{model.exampleNote}</Note>
      </View>
      {setup.script && on.length ? (
        <View style={{ gap: 8 }} testID="kaw-setup-runs">
          <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.base ?? 14, fontWeight: "600" }}>Last run</Text>
          {on.map((w) => (
            <Run key={w.name} theme={theme} setup={setup} view={model.runView(w, said.get(w.name), Date.now())} />
          ))}
        </View>
      ) : null}
    </>
  );
}

// What a program wrote, or an example: text in monospace, the end of it in view.
function Output({ theme, testID, text }: { theme: Theme; testID: string; text: string }) {
  const scroll = useRef<NativeScroll>(null);
  return (
    <ScrollView
      ref={scroll}
      testID={testID}
      onContentSizeChange={() => scroll.current?.scrollToEnd({ animated: false })}
      style={{ maxHeight: 220, borderRadius: 8, backgroundColor: theme.colors.surface2 }}
      contentContainerStyle={{ padding: 12 }}
    >
      <Text {...monoProps} selectable style={{ color: theme.colors.foreground, fontFamily: model.mono, fontSize: theme.fontSize?.sm ?? 13, wordBreak: "break-all" } as object}>
        {text}
      </Text>
    </ScrollView>
  );
}

function Run({ theme, setup, view }: { theme: Theme; setup: Setup; view: model.RunView }) {
  const { busy, error, run } = useAction();
  const refresh = useSetupRefresh();
  const [restarting, setRestarting] = useState(false);
  const color = view.tone ? { success: theme.colors.statusSuccess, danger: theme.colors.statusDanger, warning: theme.colors.statusWarning }[view.tone] : undefined;
  const again = () =>
    run(async () => {
      try {
        await api.runSetup(view.name, setup.version);
      } finally {
        await refresh();
      }
    });
  return (
    <SettingsCard testID={`kaw-setup-run-${view.name}`}>
      <View style={{ padding: 16, gap: 8 }}>
        <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 8 }}>
          <View style={{ flexGrow: 1, flexShrink: 1, flexBasis: 200, gap: 2 }}>
            <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.base ?? 14, fontWeight: "600" }}>
              {view.name}
              {view.word ? <Text style={{ color, fontWeight: "500" }}>{`  ${view.word}`}</Text> : null}
            </Text>
            <Note theme={theme}>{view.line}</Note>
          </View>
          {view.button === "run" ? <Button testID={`kaw-setup-again-${view.name}`} label="Run again" disabled={busy} onPress={again} /> : null}
          {view.button === "restart" ? <Button testID={`kaw-setup-restart-${view.name}`} label="Restart" onPress={() => setRestarting(true)} /> : null}
        </View>
        {view.output ? <Output theme={theme} testID={`kaw-setup-output-${view.name}`} text={view.output} /> : null}
        {error ? (
          <Note theme={theme} tone="danger" testID={`kaw-setup-run-error-${view.name}`}>
            {error}
          </Note>
        ) : null}
      </View>
      {restarting ? <RestartDialog theme={theme} sandbox={view.name} onClose={() => setRestarting(false)} /> : null}
    </SettingsCard>
  );
}
