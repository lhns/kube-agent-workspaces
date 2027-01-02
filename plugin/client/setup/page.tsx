// "My setup", a page of Paseo's settings: the files for the home of every sandbox, and the script.
import type { PluginSurfaceProps } from "@getpaseo/plugin/client";
import { Loading, SettingsCard } from "@getpaseo/plugin/client/ui";
import { useEffect, useState, type ReactNode } from "react";
import { Text, View } from "react-native";
import type { Setup, Workspace } from "../api";
import { Button, message, Note, useAction, type Theme } from "../controls";
import { api } from "../data";
import { onWanted, takeWanted } from "../open";
import { kept, useArrival, useAsked, useSandboxes, useSetup, useSetupRefresh, type Sent } from "./data";
import { Editor, type RegisterBeforeLeave } from "./editor";
import * as model from "./model";
import { Notes, Row } from "./notes";

// Where the page was left, kept while the app runs.
let left = "";

// `onRegisterBeforeLeave` is our Paseo's, which the published SDK doesn't have.
export function SetupSettings({ theme, layout, onRegisterBeforeLeave }: PluginSurfaceProps & { onRegisterBeforeLeave?: RegisterBeforeLeave }) {
  if (layout.platform !== "web") return <Note theme={theme}>Open Paseo in your web browser to manage your setup.</Note>;
  return (
    <View style={{ gap: 16, paddingBottom: 24 }} testID="kaw-setup-screen">
      <Page theme={theme} leaveGuard={onRegisterBeforeLeave} />
    </View>
  );
}

// `key` starts an editor anew; `id` says what it edits, "" the list.
interface View_ {
  id: string;
  key: number;
}

function Page({ theme, leaveGuard }: { theme: Theme; leaveGuard: RegisterBeforeLeave | undefined }) {
  const [view, setView] = useState<View_>(() => {
    left = takeWanted() ?? left;
    return { id: left, key: 0 };
  });
  const [deleted, setDeleted] = useState<Sent | null>(null);
  const found = useSetup();
  const boxes = useSandboxes();
  // The view whose editor is up: it stays up when its entry gets another name by being saved.
  const [up, setUp] = useState(-1);
  const go = (id: string) => {
    left = id;
    setView((v) => ({ id, key: v.key + 1 }));
    if (id) setDeleted(null);
  };
  useEffect(
    () =>
      onWanted(() => {
        const wanted = takeWanted();
        if (wanted !== undefined) go(wanted);
      }),
    [],
  );
  if (!found.data) {
    if (found.isPending) return <Loading />;
    return (
      <View style={{ gap: 12, alignItems: "flex-start" }}>
        <Note theme={theme} tone="danger" testID="kaw-error">
          {message(found.error)}
        </Note>
        <Button testID="kaw-retry" label="Try again" onPress={() => void found.refetch()} />
      </View>
    );
  }
  const setup = found.data;
  const workspaces = boxes.data ?? [];
  // A file that is gone, and nothing typed for it: the list.
  if (view.id && (up === view.key || kept.get(view.id) || model.draftOf(setup, view.id))) {
    if (up !== view.key) setUp(view.key);
    return (
      <Editor
        key={view.key}
        theme={theme}
        leaveGuard={leaveGuard}
        setup={setup}
        workspaces={workspaces}
        id={view.id}
        onId={(id) => (left = id)}
        open={go}
        onDeleted={(sent) => {
          go("");
          setDeleted(sent);
        }}
      />
    );
  }
  return <List theme={theme} setup={setup} workspaces={workspaces} deleted={deleted} open={go} />;
}

function Heading({ theme, children }: { theme: Theme; children: string }) {
  return <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.base ?? 14, fontWeight: "600" }}>{children}</Text>;
}

function Buttons({ children }: { children: ReactNode }) {
  return <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>{children}</View>;
}

function List({ theme, setup, workspaces, deleted, open }: { theme: Theme; setup: Setup; workspaces: Workspace[]; deleted: Sent | null; open(id: string): void }) {
  const { busy, error, run } = useAction();
  const refresh = useSetupRefresh();
  const arrived = useArrival(deleted, workspaces, setup.version);
  const on = workspaces.filter((w) => w.useSetup);
  const said = useAsked(setup.script ? on : [], (answer) => (answer?.script?.state === "running" ? 3000 : 10000));
  const now = Date.now();
  const unsaved = (id: string) => Boolean(kept.get(id));
  const startWith = () =>
    run(async () => {
      try {
        await model.start(api);
      } finally {
        await refresh();
      }
    });
  const add = (
    <>
      <Button testID="kaw-setup-add-file" label="Add file" onPress={() => open("new-file")} />
      <Button testID="kaw-setup-add-link" label="Add link" onPress={() => open("new-link")} />
    </>
  );
  const drafted = (["new-file", "new-link"] as const).filter(unsaved);
  // Typed, and its file is no longer in the setup.
  const lost = kept.ids().filter((id) => id.startsWith("file:") && !setup.files.some((f) => `file:${f.path}` === id));
  const rows = [
    ...setup.files.map((f) => ({ id: `file:${f.path}`, title: model.shown(f.path), line: model.fileLine(f, now) })),
    ...lost.map((id) => ({ id, title: model.shown(id.slice(5)), line: "Removed in another window" })),
    ...drafted.map((id) => ({ id: id as string, title: kept.get(id)?.path.trim() || (id === "new-link" ? "New link" : "New file"), line: "" })),
  ];
  const runs = on.map((w) => model.runView(w, said.get(w.name), now));
  return (
    <>
      <View style={{ gap: 8 }}>
        <Note theme={theme} testID="kaw-setup-about">
          {model.about}
        </Note>
        <Note theme={theme} tone="normal">
          {model.warning}
        </Note>
      </View>
      {arrived ? (
        <View style={{ gap: 8 }}>
          <Note theme={theme} tone="normal" testID="kaw-setup-saved">
            {arrived.text}
          </Note>
          {arrived.notes.map((note) => (
            <Notes key={note.key} theme={theme} sandbox={note.key} notes={[note]} onAct={() => {}} />
          ))}
        </View>
      ) : null}
      <View style={{ gap: 8 }}>
        <Heading theme={theme}>Files</Heading>
        {setup.files.length ? null : (
          <Note theme={theme} testID="kaw-setup-empty">
            {model.emptyFiles}
          </Note>
        )}
        {rows.length ? (
          <SettingsCard testID="kaw-setup-files">
            {rows.map((row, i) => (
              <Row
                key={row.id}
                theme={theme}
                testID={`kaw-setup-row-${row.id}`}
                title={row.title}
                line={[row.line, unsaved(row.id) ? "Not saved" : ""].filter(Boolean).join(" · ")}
                path={row.title.startsWith("~")}
                first={i === 0}
                onPress={() => open(row.id)}
              />
            ))}
          </SettingsCard>
        ) : null}
        <Buttons>
          {setup.files.length ? null : <Button testID="kaw-setup-start" kind="primary" label={model.startLabel} disabled={busy} onPress={startWith} />}
          {add}
        </Buttons>
        {setup.files.length ? null : <Note theme={theme}>{model.startHint}</Note>}
        {error ? (
          <Note theme={theme} tone="danger" testID="kaw-setup-error">
            {error}
          </Note>
        ) : null}
      </View>
      <View style={{ gap: 8 }}>
        <Heading theme={theme}>Setup script</Heading>
        {setup.script || unsaved("script") ? (
          <SettingsCard>
            <Row
              theme={theme}
              testID="kaw-setup-script"
              title={model.scriptName(kept.get("script")?.content ?? setup.script?.content ?? "")}
              line={[model.scriptLine(kept.get("script")?.content ?? setup.script?.content ?? "", runs), unsaved("script") ? "Not saved" : ""].filter(Boolean).join(" · ")}
              first
              onPress={() => open("script")}
            />
          </SettingsCard>
        ) : (
          <>
            <Note theme={theme}>{model.noScript}</Note>
            <Buttons>
              <Button testID="kaw-setup-add-script" label="Add script" onPress={() => open("script")} />
            </Buttons>
          </>
        )}
      </View>
      {setup.files.length || setup.script ? (
        <Note theme={theme} testID="kaw-setup-footer">
          {model.footer(setup, workspaces)}
        </Note>
      ) : null}
    </>
  );
}
