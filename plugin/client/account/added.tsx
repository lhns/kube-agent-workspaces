// The step after an account was added, by pasting or by signing in.
import { Modal } from "@getpaseo/plugin/client/ui";
import { useEffect, useState } from "react";
import { View } from "react-native";
import type { Workspace } from "../api";
import { Button, Note, type Theme } from "../controls";
import { useAccounts } from "./data";
import { RestartNotice } from "./restart";

// After saving: running sandboxes get it by themselves, but one from an older image needs a restart.
export function Added({ theme, label, sandbox, onClose }: { theme: Theme; label: string; sandbox: Workspace | undefined; onClose(): void }) {
  // The server notices a moment after the account was added.
  const [waited, setWaited] = useState(false);
  const accounts = useAccounts(true, !waited);
  const needed = Boolean(sandbox && accounts.data?.restartNeeded.includes(sandbox.name));
  const [asked, setAsked] = useState(false);
  useEffect(() => {
    const timer = setTimeout(() => setWaited(true), 12000);
    return () => clearTimeout(timer);
  }, []);
  useEffect(() => {
    if (needed) setAsked(true);
  }, [needed]);
  return (
    <Modal title="Account added" open onOpenChange={(open) => !open && onClose()}>
      <Modal.Content>
        <Note theme={theme} tone="normal" testID="kaw-added">
          {`${label} was added.`}
        </Note>
        {sandbox && asked ? (
          <RestartNotice theme={theme} name={sandbox.name} onClose={onClose} />
        ) : (
          <>
            <Note theme={theme}>Your running sandboxes get it within a few seconds.</Note>
            <View style={{ flexDirection: "row", justifyContent: "flex-end" }}>
              <Button testID="kaw-added-done" kind="primary" label="Done" onPress={onClose} />
            </View>
          </>
        )}
      </Modal.Content>
    </Modal>
  );
}
