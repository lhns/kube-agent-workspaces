import { useState } from "react";
import { View } from "react-native";
import { Button, message, Note, type Theme } from "../controls";
import { restart, useRefreshAccounts, useRestarting } from "./data";

// Offers to restart a sandbox, and says how far it is.
export function RestartNotice({ theme, name, onClose }: { theme: Theme; name: string; onClose(): void }) {
  const state = useRestarting(name);
  const refresh = useRefreshAccounts();
  const [done, setDone] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const start = () => {
    setError(null);
    restart.run(name).then(
      () => {
        setDone(true);
        void refresh();
      },
      (e) => setError(message(e)),
    );
  };
  return (
    <View style={{ gap: 16 }}>
      <Note theme={theme} tone="normal" testID="kaw-restart-status">
        {done
          ? `${name} is back and has the account.`
          : state
            ? `${state === "stopping" ? "Stopping" : "Starting"} ${name}… This takes a moment.`
            : `${name} gets it after a restart. Agents running in it are interrupted.`}
      </Note>
      {error ? (
        <Note theme={theme} tone="danger" testID="kaw-dialog-error">
          {error}
        </Note>
      ) : null}
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
        {done || state ? (
          <Button theme={theme} wide testID="kaw-added-done" kind="primary" label={done ? "Done" : "Close"} onPress={onClose} />
        ) : (
          <>
            <Button theme={theme} wide testID="kaw-added-done" label="Later" onPress={onClose} />
            <Button theme={theme} wide testID="kaw-restart" kind="primary" label="Restart now" onPress={start} />
          </>
        )}
      </View>
    </View>
  );
}
