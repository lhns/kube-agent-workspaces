// "Use my setup" on a sandbox's card, and below it only what needs attention.
import { SettingsSwitch } from "@getpaseo/plugin/client/ui";
import { useState } from "react";
import { View } from "react-native";
import type { Setup, Workspace } from "../api";
import { Note, useAction, type Theme } from "../controls";
import { api, useRefresh } from "../data";
import { openSetup } from "../open";
import { rememberSwitch, something, switchedOff, useAsked, useSetupRefresh } from "./data";
import { cardNotes, keptNote, saysTakenOut, switchHint, switchLabel, takenOut, type Act } from "./model";
import { KeptDialog, Notes, RestartDialog } from "./notes";

export function SetupOnCard({ theme, workspace, setup, onDisk }: { theme: Theme; workspace: Workspace; setup: Setup; onDisk(): void }) {
  const { name, useSetup } = workspace;
  const refresh = useRefresh();
  const refreshSetup = useSetupRefresh();
  const { busy, error, run } = useAction();
  const [asked, setAsked] = useState<"list" | "restart" | null>(null);
  // Paseo can keep the screen alive behind another page.
  const said = useAsked([workspace], (answer) => (answer?.script?.state === "running" ? 3000 : 10000), true).get(name);
  const notes = cardNotes(workspace, said, something(setup));
  const out = saysTakenOut(workspace, switchedOff().includes(name), Boolean(setup.script));

  const act = (what: Act) => {
    if (what.kind === "script") return openSetup("script");
    if (what.kind === "disk") return onDisk();
    if (what.kind === "list" || what.kind === "restart") return setAsked(what.kind);
    if (what.kind === "run")
      run(async () => {
        try {
          await api.runSetup(name, setup.version);
        } finally {
          await refreshSetup();
        }
      });
  };

  return (
    <View testID={`kaw-setup-${name}`} style={{ borderTopWidth: 1, borderTopColor: theme.colors.border }}>
      <SettingsSwitch
        testID={`kaw-use-setup-${name}`}
        label={switchLabel}
        hint={out ? takenOut : switchHint}
        value={useSetup === true}
        disabled={busy}
        onValueChange={(on) =>
          run(async () => {
            await api.patch(name, { useSetup: on });
            rememberSwitch(name, on);
            await Promise.all([refresh(), refreshSetup()]);
          })
        }
      />
      {notes.length || error ? (
        <View style={{ paddingHorizontal: 16, paddingBottom: 12, gap: 8 }}>
          <Notes theme={theme} sandbox={name} notes={notes} onAct={act} />
          {error ? (
            <Note theme={theme} tone="danger">
              {error}
            </Note>
          ) : null}
        </View>
      ) : null}
      {asked === "list" && said ? (
        <KeptDialog theme={theme} sandbox={name} notes={said.kept.map((k) => keptNote(name, k, useSetup === true))} onClose={() => setAsked(null)} />
      ) : null}
      {asked === "restart" ? <RestartDialog theme={theme} sandbox={name} onClose={() => setAsked(null)} /> : null}
    </View>
  );
}
