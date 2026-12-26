// The two kinds of accounts on the Accounts page are built alike: a heading and a line, the
// button that adds one beside them, then the list, or a line in a box while there is none.
import { SettingsCard } from "@getpaseo/plugin/client/ui";
import type { ReactNode } from "react";
import { Text, View } from "react-native";
import { Note, type Theme } from "../controls";

export function Section({
  theme,
  testID,
  title,
  line,
  add,
  empty,
  children,
}: {
  theme: Theme;
  testID: string;
  title: string;
  line: string;
  add: ReactNode;
  // Set while there is nothing to list.
  empty: { testID: string; text: string } | null;
  children: ReactNode;
}) {
  return (
    <View testID={testID} style={{ gap: 12 }}>
      <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 12 }}>
        <View style={{ flexShrink: 1, flexBasis: 260, flexGrow: 1, gap: 4 }}>
          <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.lg ?? 16, fontWeight: "600" }}>{title}</Text>
          <Note theme={theme}>{line}</Note>
        </View>
        {add}
      </View>
      {empty ? (
        <SettingsCard testID={empty.testID}>
          <View style={{ padding: 16 }}>
            <Note theme={theme}>{empty.text}</Note>
          </View>
        </SettingsCard>
      ) : (
        children
      )}
    </View>
  );
}
