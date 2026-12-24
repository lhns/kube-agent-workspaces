// Signing in at a sandbox's model selector. Paseo shows the item in the composers of the sandboxes
// reached through this server (patches/paseo/0005), with the sandbox as its host.
import { useComposer, type PluginComposerItemProps } from "@getpaseo/plugin/client";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { View } from "react-native";
import { Button } from "./controls";
import { api } from "./data";
import { folder } from "./model";
import { SignInDialog } from "./signin/dialog";
import { accounts } from "./signin/signin";

// Claude Code's and Codex's providers, by what the user knows the account as.
const services = { claude: "Claude", codex: "ChatGPT" } as const;

export function SignInItem({ theme, host, layout }: PluginComposerItemProps) {
  const provider = useComposer().agent.provider;
  const account = accounts.find((a) => a.id === provider && a.id !== "github");
  // Only the user's sandboxes get the button, which the user API lists.
  const sandboxes = useQuery({
    queryKey: ["sandboxes"],
    queryFn: api.workspaces,
    enabled: Boolean(account) && layout.platform === "web",
    retry: false,
  });
  const [open, setOpen] = useState(false);
  const sandbox = sandboxes.data?.find((w) => w.serverID === host.id);
  if (!account || !sandbox) return null;
  const service = services[account.id as keyof typeof services];
  const close = () => setOpen(false);
  return (
    <View style={{ alignItems: "flex-start" }}>
      {/* Nothing says whether the account is signed in without running its command, so it doesn't either. */}
      <Button
        theme={theme}
        small
        testID="kaw-composer-signin"
        label={`${service} account`}
        accessibilityLabel={`Sign in to ${service}`}
        onPress={() => setOpen(true)}
      />
      {open ? (
        <SignInDialog
          // Its own state per account.
          key={account.id}
          theme={theme}
          serverId={host.id}
          directory={folder(sandbox)}
          name={sandbox.name}
          account={account}
          costs={Boolean(sandbox.cost)}
          onDone={close}
          onClose={close}
        />
      ) : null}
    </View>
  );
}
