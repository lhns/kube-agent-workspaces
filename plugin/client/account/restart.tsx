import { useHosts } from "@getpaseo/plugin/client";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { View } from "react-native";
import { Button, message, Note, type Theme } from "../controls";
import { api } from "../data";
import { restart, useRefreshAccounts, useRestarting } from "./data";

// Offers to restart a sandbox, and says how far it is.
export function RestartNotice({ theme, name, onClose }: { theme: Theme; name: string; onClose(): void }) {
  const state = useRestarting(name);
  const refresh = useRefreshAccounts();
  const [ran, setRan] = useState(false);
  // It runs a few seconds before Paseo is connected to it again, and until then nothing can be sent.
  const id = useQuery({ queryKey: ["sandboxes"], queryFn: api.workspaces, retry: false }).data?.find((w) => w.name === name)?.serverID;
  const online = useHosts().some((h) => h.serverId === id && h.status === "online");
  const done = ran && online;
  const [error, setError] = useState<string | null>(null);
  const start = () => {
    setError(null);
    restart.run(name).then(
      () => {
        setRan(true);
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
          : state || ran
            ? `${state === "stopping" ? "Stopping" : "Starting"} ${name}… This takes a moment.`
            : `${name} gets it after a restart. Agents running in it are interrupted.`}
      </Note>
      {error ? (
        <Note theme={theme} tone="danger" testID="kaw-dialog-error">
          {error}
        </Note>
      ) : null}
      <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
        {ran || state ? (
          <Button wide testID="kaw-added-done" kind="primary" label={done ? "Done" : "Close"} onPress={onClose} />
        ) : (
          <>
            <Button wide testID="kaw-added-done" label="Later" onPress={onClose} />
            <Button wide testID="kaw-restart" kind="primary" label="Restart now" onPress={start} />
          </>
        )}
      </View>
    </View>
  );
}
