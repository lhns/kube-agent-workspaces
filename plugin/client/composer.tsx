// Signing in at a sandbox's model selector. Paseo shows the item in the composers of the sandboxes
// reached through this server (patches/paseo/0005), with the sandbox as its host.
import { useComposer, type PluginComposerItemProps } from "@getpaseo/plugin/client";
import { Icon } from "@getpaseo/plugin/client/ui";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Pressable, Text, View, type PressableStateCallbackType } from "react-native";
import { useAccounts } from "./account/data";
import type { Theme } from "./controls";
import { api } from "./data";
import { folder } from "./model";
import { SignInDialog } from "./signin/dialog";
import { accounts, type Account } from "./signin/signin";

// Claude Code's and Codex's providers, by what the user knows the account as.
const services = { claude: "Claude", codex: "ChatGPT" } as const;

// Whether this Paseo picks models by account, which offers signing in itself.
let picks = false;
export function lendModelAccounts(supported: boolean): void {
  picks = supported;
}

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
  // With accounts the model picker has it, as "Sign in here".
  const kept = useAccounts(picks && Boolean(sandbox));
  if (!sandbox || (picks && (kept.isPending || kept.data?.enabled))) return null;
  const service = (account: Account) => services[account.id as keyof typeof services];
  const close = () => setOpen(null);
  return (
    <View style={layout.compact ? { gap: 4 } : { flexDirection: "row", flexWrap: "wrap", gap: 4 }}>
      {/* Nothing says whether an account is signed in without running its command, so no button does either. */}
      {offered.map((account) => (
        <AccountControl
          key={account.id}
          theme={theme}
          compact={layout.compact}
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

// Drawn as Paseo draws its own composer controls (composer/agent-controls/control.tsx): a quiet
// pill in the toolbar, and a row in the sheet a phone has instead.
function AccountControl({
  theme,
  compact,
  testID,
  label,
  accessibilityLabel,
  onPress,
}: {
  theme: Theme;
  compact: boolean;
  testID: string;
  label: string;
  accessibilityLabel: string;
  onPress(): void;
}) {
  return (
    <Pressable
      testID={testID}
      accessibilityRole="button"
      accessibilityLabel={accessibilityLabel}
      onPress={onPress}
      // (Paseo's web app also says when the pointer is over it.)
      style={({ pressed, hovered }: PressableStateCallbackType & { hovered?: boolean }) => ({
        flexDirection: "row",
        alignItems: "center",
        gap: compact ? 8 : 4,
        minHeight: compact ? 44 : 28,
        paddingHorizontal: compact ? 16 : 8,
        marginHorizontal: compact ? -4 : 0,
        borderRadius: compact ? 16 : 999,
        backgroundColor: pressed || hovered ? theme.colors.surface2 : compact ? theme.colors.surface1 : "transparent",
      })}
    >
      <View style={compact ? { width: 20, alignItems: "center" } : null}>
        <Icon name="CircleUser" size={16} color={theme.colors.foregroundMuted} />
      </View>
      <Text style={{ color: compact ? theme.colors.foreground : theme.colors.foregroundMuted, fontSize: theme.fontSize?.base ?? 14, fontWeight: "400" }} numberOfLines={1}>
        {label}
      </Text>
    </Pressable>
  );
}
