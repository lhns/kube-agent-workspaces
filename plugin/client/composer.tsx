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
import { accounts, type Account } from "./signin/signin";

// Claude Code's and Codex's providers, by what the user knows the account as.
const services = { claude: "Claude", codex: "ChatGPT" } as const;

export function SignInItem({ theme, host, layout }: PluginComposerItemProps) {
  const provider = useComposer().agent.provider;
  // A new browser's first chat has no model chosen: both are offered then. Else the chosen one's.
  const offered = accounts.filter((a) => a.id !== "github" && (provider === null || a.id === provider));
  // Only the user's sandboxes get the button, which the user API lists.
  const sandboxes = useQuery({
    queryKey: ["sandboxes"],
    queryFn: api.workspaces,
    enabled: offered.length > 0 && layout.platform === "web",
    retry: false,
  });
  const [open, setOpen] = useState<Account | null>(null);
  const sandbox = sandboxes.data?.find((w) => w.serverID === host.id);
  if (!sandbox) return null;
  const service = (account: Account) => services[account.id as keyof typeof services];
  const close = () => setOpen(null);
  return (
    <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
      {/* Nothing says whether an account is signed in without running its command, so no button does either. */}
      {offered.map((account) => (
        <Button
          key={account.id}
          theme={theme}
          small
          testID={`kaw-composer-signin-${account.id}`}
          label={`${service(account)} account`}
          accessibilityLabel={`Sign in to ${service(account)}`}
          onPress={() => setOpen(account)}
        />
      ))}
      {open ? (
        <SignInDialog
          // Its own state per account.
          key={open.id}
          theme={theme}
          serverId={host.id}
          directory={folder(sandbox)}
          name={sandbox.name}
          account={open}
          costs={Boolean(sandbox.cost)}
          onDone={close}
          onClose={close}
        />
      ) : null}
    </View>
  );
}
