// The few pieces Paseo's UI kit doesn't have, in its theme, and how an action runs.
import type { PluginScreenProps } from "@getpaseo/plugin/client";
import * as ui from "@getpaseo/plugin/client/ui";
import { useCallback, useRef, useState, type ComponentType, type ReactNode } from "react";
import { Button as PlainButton, Text, View, type ViewStyle } from "react-native";
import { guard } from "./model";

export type Theme = PluginScreenProps["theme"];

// Paseo's own button, which our Paseo lends to plugins (patches/paseo/0017) and the published
// SDK's types don't have. Stock Paseo gets React Native's.
interface PaseoButtonProps {
  variant: "default" | "secondary" | "destructive" | "remove";
  testID: string;
  disabled: boolean;
  accessibilityLabel: string | undefined;
  style: ViewStyle | undefined;
  onPress(): void;
  children: string;
}
const PaseoButton = (ui as { Button?: ComponentType<PaseoButtonProps> }).Button;
const variants = { primary: "default", secondary: "secondary", danger: "destructive", remove: "remove" } as const;
// Sharing the line, as at the foot of Paseo's own dialogs.
const sharing: ViewStyle = { flexGrow: 1, flexBasis: 0 };

export function Button({
  label,
  onPress,
  testID,
  disabled = false,
  kind = "secondary",
  wide = false,
  accessibilityLabel,
}: {
  label: string;
  onPress(): void;
  testID: string;
  disabled?: boolean;
  // "remove" asks before it removes; "danger" is the button that then does it.
  kind?: "primary" | "secondary" | "danger" | "remove";
  wide?: boolean;
  // What screen readers say, where the label alone says too little.
  accessibilityLabel?: string;
}) {
  if (!PaseoButton) return <PlainButton title={label} onPress={onPress} testID={testID} disabled={disabled} accessibilityLabel={accessibilityLabel} />;
  return (
    <PaseoButton
      variant={variants[kind]}
      testID={testID}
      disabled={disabled}
      accessibilityLabel={accessibilityLabel}
      style={wide ? sharing : undefined}
      onPress={onPress}
    >
      {label}
    </PaseoButton>
  );
}

// Paseo's segmented control and its forges' marks, lent like the button (patches/paseo/0018).
interface SegmentedProps<T extends string> {
  options: { value: T; label: string; testID: string; icon?(props: { color: string; size: number }): ReactNode }[];
  value: T;
  onValueChange(value: T): void;
  fill: boolean;
}
const PaseoSegmented = (ui as { SegmentedControl?: <T extends string>(props: SegmentedProps<T>) => ReactNode }).SegmentedControl;
const PaseoGitIcon = (ui as { GitIcon?: ComponentType<{ forge?: string; size?: number; color?: string }> }).GitIcon;

export function Segmented<T extends string>(props: Omit<SegmentedProps<T>, "fill">) {
  if (PaseoSegmented) return <PaseoSegmented {...props} fill />;
  return (
    <View style={{ flexDirection: "row", gap: 8 }}>
      {props.options.map((o) => (
        <Button key={o.value} wide testID={o.testID} kind={o.value === props.value ? "primary" : "secondary"} label={o.label} onPress={() => props.onValueChange(o.value)} />
      ))}
    </View>
  );
}

// The forge's mark for an account or a server of it, git's icon for any other.
export function GitIcon({ forge, size = 16, color }: { forge?: string | undefined; size?: number; color: string }) {
  return PaseoGitIcon ? <PaseoGitIcon {...(forge ? { forge } : {})} size={size} color={color} /> : null;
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
  tone?: "muted" | "normal" | "warning" | "danger";
  testID?: string;
  center?: boolean;
}) {
  const color = { muted: theme.colors.foregroundMuted, normal: theme.colors.foreground, warning: theme.colors.statusWarning, danger: theme.colors.statusDanger }[tone];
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
