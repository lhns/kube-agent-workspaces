// What is said of a sandbox's setup, with the button that helps: on its card and on the page.
import { Modal, SettingsCard } from "@getpaseo/plugin/client/ui";
import { useState } from "react";
import { Pressable, Text, View } from "react-native";
import { restart } from "../account/data";
import { Button, message, Note as Line, useAction, type Theme } from "../controls";
import { api } from "../data";
import { Dialog } from "../dialogs";
import { useSetupRefresh } from "./data";
import { mono, shown, type Act, type Note } from "./model";

// Our Paseo puts the interface's font on all text but what is marked as monospace.
export const monoProps = { dataSet: { pmono: true } } as object;

// A sentence, its paths in monospace. Text only, whatever a sandbox called a file.
export function Sentence({ theme, note, testID }: { theme: Theme; note: Note; testID?: string }) {
  return (
    <View testID={testID} style={{ gap: 2 }}>
      <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.base ?? 14, lineHeight: 20 }}>
        {note.parts.map((part, i) =>
          typeof part === "string" ? (
            part
          ) : (
            <Text key={i} {...monoProps} style={{ fontFamily: mono }}>
              {shown(part.path)}
            </Text>
          ),
        )}
      </Text>
      {note.sub ? <Text style={{ color: theme.colors.foregroundMuted, fontSize: theme.fontSize?.sm ?? 13 }}>{note.sub}</Text> : null}
    </View>
  );
}

// The sentences with their buttons. "Use mine" and "Remove" send what the sentence was made of,
// and a refusal shows what is there now before anything is asked again.
export function Notes({
  theme,
  sandbox,
  notes,
  onAct,
}: {
  theme: Theme;
  sandbox: string;
  notes: Note[];
  // What isn't about a file: the caller's.
  onAct(act: Act): void;
}) {
  const { busy, error, run } = useAction();
  const refresh = useSetupRefresh();
  if (!notes.length && !error) return null;
  const act = (what: Act) => {
    if (what.kind !== "use" && what.kind !== "remove") return onAct(what);
    run(async () => {
      try {
        await api.replaceInSandbox(sandbox, what.path, what.seen);
      } finally {
        await refresh();
      }
    });
  };
  return (
    <View style={{ gap: 8 }}>
      {notes.map((note) => (
        <View key={note.key} style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 8 }}>
          <View style={{ flexGrow: 1, flexShrink: 1, flexBasis: 220, minWidth: 0 }}>
            <Sentence theme={theme} note={note} testID={`kaw-setup-note-${sandbox}-${note.key}`} />
          </View>
          {note.button ? (
            <Button testID={`kaw-setup-do-${sandbox}-${note.key}`} label={note.button.label} disabled={busy} onPress={() => act(note.button!.act)} />
          ) : null}
        </View>
      ))}
      {error ? (
        <Line theme={theme} tone="danger" testID={`kaw-setup-refused-${sandbox}`}>
          {error}
        </Line>
      ) : null}
    </View>
  );
}

// Every file that stays as it is, where there are too many for the card.
export function KeptDialog({ theme, sandbox, notes, onClose }: { theme: Theme; sandbox: string; notes: Note[]; onClose(): void }) {
  return (
    <Modal title={`Files that stay as they are in ${sandbox}`} open onOpenChange={(open) => !open && onClose()}>
      <Modal.Content>
        <SettingsCard testID="kaw-setup-kept">
          <View style={{ padding: 16, gap: 12 }}>
            <Notes theme={theme} sandbox={sandbox} notes={notes} onAct={() => {}} />
          </View>
        </SettingsCard>
        <Button testID="kaw-setup-kept-close" label="Close" onPress={onClose} />
      </Modal.Content>
    </Modal>
  );
}

export function RestartDialog({ theme, sandbox, onClose }: { theme: Theme; sandbox: string; onClose(): void }) {
  const [failed, setFailed] = useState<string | null>(null);
  const refresh = useSetupRefresh();
  return (
    <Dialog
      theme={theme}
      title={`Restart ${sandbox}?`}
      action="Restart"
      onSubmit={async () => {
        // Goes on by itself: the card says how far it is.
        void restart.run(sandbox).then(refresh, (e) => setFailed(message(e)));
      }}
      onClose={onClose}
    >
      <Line theme={theme} tone="normal">
        A running answer ends, as does whatever else agents are doing in it. Your files stay.
      </Line>
      {failed ? (
        <Line theme={theme} tone="danger">
          {failed}
        </Line>
      ) : null}
    </Dialog>
  );
}

// A row of a list, which opens what it names.
export function Row({ theme, testID, title, line, path = false, onPress, first }: { theme: Theme; testID: string; title: string; line?: string; path?: boolean; onPress(): void; first: boolean }) {
  return (
    <Pressable
      testID={testID}
      accessibilityRole="button"
      accessibilityLabel={title}
      onPress={onPress}
      style={{ flexDirection: "row", alignItems: "center", gap: 12, padding: 16, borderTopWidth: first ? 0 : 1, borderTopColor: theme.colors.border }}
    >
      <View style={{ flex: 1, minWidth: 0, gap: 4 }}>
        <Text numberOfLines={2} {...(path ? monoProps : {})} style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.base ?? 14, ...(path ? { fontFamily: mono } : {}), wordBreak: "break-all" } as object}>
          {title}
        </Text>
        {line ? <Text style={{ color: theme.colors.foregroundMuted, fontSize: theme.fontSize?.sm ?? 13 }}>{line}</Text> : null}
      </View>
      <Text style={{ color: theme.colors.foregroundMuted, fontSize: 18 }}>›</Text>
    </Pressable>
  );
}
