// The projects of a sandbox, as its card shows them.
import { useProject, useProjects, useWorkspaces, type PluginScreenProps } from "@getpaseo/plugin/client";
import { Icon, ProjectIcon } from "@getpaseo/plugin/client/ui";
import { ActivityIndicator, Pressable, Text, View, type PressableStateCallbackType } from "react-native";
import type { Pending, Known } from "../shared/projects";
import type { Workspace } from "./api";
import { Note, type Theme } from "./controls";
import { compose, openProjectPage, projectRef } from "./open";

type Navigation = PluginScreenProps["navigation"];
type Ref = ReturnType<typeof projectRef>;

// While the sandbox is on, what Paseo knows of it; else what it held when last looked at.
export function ProjectRows({
  theme,
  workspace,
  on,
  known,
  pending,
  navigation,
}: {
  theme: Theme;
  workspace: Workspace;
  on: boolean;
  known: Known[] | undefined;
  // Those not done.
  pending: Pending[];
  navigation: Navigation;
}) {
  const live = useProjects({ hosts: [workspace.serverID], orderBy: "displayName" });
  const rows = on
    ? live.map((ref) => <LiveRow key={ref.id} theme={theme} project={ref} navigation={navigation} />)
    : (known ?? []).map((p) => <Row key={p.id} theme={theme} project={projectRef(workspace.serverID, p.id)} name={p.name} />);
  const all = [
    ...rows,
    ...pending.map((p) => <Row key={p.id} theme={theme} name={p.name} state={p.state === "failed" ? "failed" : "pending"} onPress={() => openProjectPage(p.id, p.name)} />),
  ];
  if (!all.length) {
    // Nothing is known of one that was never seen on.
    const none = workspace.powerState === "Off" && !known ? "Start the sandbox to see its projects." : "No projects yet";
    return (
      <Note theme={theme} testID={`kaw-projects-${workspace.name}`}>
        {none}
      </Note>
    );
  }
  return (
    <View testID={`kaw-projects-${workspace.name}`} style={{ gap: 8 }}>
      <View style={{ borderWidth: 1, borderColor: theme.colors.border, borderRadius: 8, overflow: "hidden", backgroundColor: on ? theme.colors.surface0 : "transparent" }}>
        {all.map((row, index) => (
          <View key={row.key} style={index ? { borderTopWidth: 1, borderTopColor: theme.colors.border } : null}>
            {row}
          </View>
        ))}
      </View>
      {workspace.powerState === "Off" && rows.length ? (
        <Text style={{ color: theme.colors.foregroundMuted, fontSize: theme.fontSize?.sm ?? 13 }}>Start the sandbox to open its projects.</Text>
      ) : null}
    </View>
  );
}

const lastUse = (w: { lastPromptAt: string | null; createdAt: string | null }) => w.lastPromptAt ?? w.createdAt ?? "";

// Opens the workspace used last, or else the page for a new one.
function LiveRow({ theme, project, navigation }: { theme: Theme; project: Ref; navigation: Navigation }) {
  const name = useProject(project, (p) => p.displayName) ?? "";
  const last = useWorkspaces({
    hosts: [project.hostId],
    where: (w) => w.projectId === project.id,
    orderBy: (a, b) => lastUse(b).localeCompare(lastUse(a)),
  })[0];
  const open = () => {
    if (last && navigation) navigation.openWorkspace({ serverId: project.hostId, workspaceId: last.id });
    else compose(project.hostId, project.id);
  };
  return <Row theme={theme} project={project} name={name} onPress={open} />;
}

function Row({
  theme,
  project,
  name,
  state,
  onPress,
}: {
  theme: Theme;
  // Not there while it is set up.
  project?: Ref;
  name: string;
  state?: "pending" | "failed";
  onPress?(): void;
}) {
  return (
    <Pressable
      testID={`kaw-row-${name}`}
      accessibilityRole="button"
      accessibilityState={{ disabled: !onPress }}
      disabled={!onPress}
      onPress={onPress}
      style={({ pressed, hovered }: PressableStateCallbackType & { hovered?: boolean }) => ({
        flexDirection: "row",
        alignItems: "center",
        gap: 10,
        minHeight: 38,
        paddingHorizontal: 12,
        backgroundColor: pressed || hovered ? theme.colors.surface2 : "transparent",
        opacity: onPress ? 1 : 0.5,
      })}
    >
      <View style={{ width: 16, alignItems: "center" }}>
        {project ? (
          <ProjectIcon project={project} displayName={name} />
        ) : state === "failed" ? (
          <Icon name="TriangleAlert" size={16} color={theme.colors.statusDanger} />
        ) : (
          <ActivityIndicator size={14} color={theme.colors.foregroundMuted} />
        )}
      </View>
      <Text style={{ flexShrink: 1, color: theme.colors.foreground, fontSize: theme.fontSize?.base ?? 14 }} numberOfLines={1}>
        {name}
      </Text>
    </Pressable>
  );
}
