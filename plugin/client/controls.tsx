// The few pieces Paseo's UI kit doesn't have, in its theme, and how an action runs.
import type { PluginScreenProps } from "@getpaseo/plugin/client";
import { useCallback, useRef, useState } from "react";
import { Pressable, Text, useWindowDimensions } from "react-native";
import { guard } from "./model";

export type Theme = PluginScreenProps["theme"];

export function Button({
  theme,
  label,
  onPress,
  testID,
  disabled = false,
  kind = "secondary",
  small = false,
  wide = false,
  accessibilityLabel,
}: {
  theme: Theme;
  label: string;
  onPress(): void;
  testID: string;
  disabled?: boolean;
  kind?: "primary" | "secondary" | "danger";
  small?: boolean;
  // Round and sharing the line, as at the foot of Paseo's own dialogs.
  wide?: boolean;
  // What screen readers say, where the label alone says too little.
  accessibilityLabel?: string;
}) {
  const primary = kind === "primary";
  // Big enough to tap on a phone.
  const phone = useWindowDimensions().width < 600;
  return (
    <Pressable
      testID={testID}
      accessibilityRole="button"
      accessibilityLabel={accessibilityLabel}
      accessibilityState={{ disabled }}
      disabled={disabled}
      onPress={onPress}
      style={{
        minHeight: phone ? 40 : small ? 28 : 36,
        justifyContent: "center",
        alignItems: "center",
        paddingHorizontal: small ? 10 : 14,
        borderRadius: wide ? 999 : 8,
        ...(wide ? { flexGrow: 1, flexBasis: 0 } : null),
        borderWidth: 1,
        borderColor: primary ? theme.colors.accent : theme.colors.border,
        backgroundColor: primary ? theme.colors.accent : theme.colors.surface2,
        opacity: disabled ? 0.5 : 1,
      }}
    >
      <Text
        style={{
          color: primary ? theme.colors.accentForeground : kind === "danger" ? theme.colors.statusDanger : theme.colors.foreground,
          fontSize: small ? (theme.fontSize?.sm ?? 13) : (theme.fontSize?.base ?? 14),
          fontWeight: "500",
        }}
      >
        {label}
      </Text>
    </Pressable>
  );
}

export function Note({
  theme,
  children,
  tone = "muted",
  testID,
  center = false,
}: {
  theme: Theme;
  children: string;
  tone?: "muted" | "normal" | "danger";
  testID?: string;
  center?: boolean;
}) {
  const color = { muted: theme.colors.foregroundMuted, normal: theme.colors.foreground, danger: theme.colors.statusDanger }[tone];
  return (
    <Text testID={testID} style={{ color, fontSize: theme.fontSize?.base ?? 14, lineHeight: 20, textAlign: center ? "center" : "auto" }}>
      {children}
    </Text>
  );
}

export function inputStyle(theme: Theme) {
  return {
    minHeight: 40,
    paddingHorizontal: 10,
    borderWidth: 1,
    borderRadius: 8,
    borderColor: theme.colors.border,
    backgroundColor: theme.colors.surface2,
    color: theme.colors.foreground,
    fontSize: theme.fontSize?.base ?? 14,
  };
}

export function message(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

// Runs one action at a time and keeps what went wrong.
export function useAction() {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const once = useRef(guard()).current;
  const run = useCallback(
    (action: () => Promise<void>) =>
      void once(async () => {
        setBusy(true);
        setError(null);
        try {
          await action();
        } catch (e) {
          setError(message(e));
        } finally {
          setBusy(false);
        }
      }),
    [once],
  );
  return { busy, error, run };
}
