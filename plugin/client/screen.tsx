import { getPaseoClient, useHosts, type PluginScreenProps } from "@getpaseo/plugin/client";
import { Loading, ScrollView, SettingsCard } from "@getpaseo/plugin/client/ui";
import { useState } from "react";
import { Text, View } from "react-native";
import { ApiError, type Options, type Workspace } from "./api";
import { Button, message, Note, useAction, type Theme } from "./controls";
import { api, useOptions, useOverview, useRefresh } from "./data";
import { AccessDialog, CreateDialog, DeleteDialog, DiskDialog, StopDialog } from "./dialogs";
import { costText, folder, sizeText, stateLabel } from "./model";

type Navigation = PluginScreenProps["navigation"];
type Asked = { what: "access" | "disk" | "stop" | "delete"; workspace: Workspace } | { what: "create" } | null;

export function WorkspacesScreen({ theme, layout, navigation }: PluginScreenProps) {
  const page = { flex: 1, backgroundColor: theme.colors.surface0 };
  // The API is on the origin of the web app; the desktop and phone apps have none.
  if (layout.platform !== "web") {
    return (
      <View style={[page, { padding: 16 }]}>
        <Note theme={theme}>Open Paseo in your web browser to manage your workspaces.</Note>
      </View>
    );
  }
  return (
    <ScrollView style={page} contentContainerStyle={{ padding: layout.compact ? 12 : 24, alignItems: "center" }} testID="kaw-screen">
      <View style={{ width: "100%", maxWidth: 720, gap: 16 }}>
        <Workspaces theme={theme} navigation={navigation} />
      </View>
    </ScrollView>
  );
}

function Workspaces({ theme, navigation }: { theme: Theme; navigation: Navigation }) {
  const overview = useOverview();
  const options = useOptions();
  const [asked, setAsked] = useState<Asked>(null);
  const close = () => setAsked(null);
  const signedOut = overview.error instanceof ApiError && overview.error.signedOut;
  const problem = overview.error ? (
    <Note theme={theme} tone="danger" testID="kaw-error">
      {message(overview.error)}
    </Note>
  ) : null;

  if (!overview.data) {
    if (overview.isPending) return <Loading />;
    return (
      <View style={{ gap: 12, alignItems: "flex-start" }}>
        {problem}
        {signedOut ? null : <Button theme={theme} testID="kaw-retry" label="Try again" onPress={() => void overview.refetch()} />}
      </View>
    );
  }

  const { me, workspaces } = overview.data;
  return (
    <>
      {problem}
      <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 12 }}>
        <View style={{ flexShrink: 1 }}>
          {me.cost ? (
            <Note theme={theme} tone="normal" testID="kaw-month">
              {`Model costs this month: ${costText(me.cost)}`}
            </Note>
          ) : null}
        </View>
        <Button theme={theme} testID="kaw-new" kind="primary" label="New workspace" onPress={() => setAsked({ what: "create" })} />
      </View>
      {workspaces.length === 0 ? (
        <Note theme={theme} testID="kaw-empty">
          You have no workspaces yet. A workspace is a place of its own where coding agents work on your files.
        </Note>
      ) : null}
      {workspaces.map((workspace) => (
        <Card
          key={workspace.name}
          theme={theme}
          workspace={workspace}
          options={options.data}
          navigation={navigation}
          ask={(what) => setAsked({ what, workspace })}
        />
      ))}
      {asked?.what === "create" ? <CreateDialog theme={theme} onClose={close} /> : null}
      {asked?.what === "access" && options.data ? <AccessDialog theme={theme} workspace={asked.workspace} options={options.data} onClose={close} /> : null}
      {asked?.what === "disk" ? <DiskDialog theme={theme} workspace={asked.workspace} onClose={close} /> : null}
      {asked?.what === "stop" ? <StopDialog theme={theme} workspace={asked.workspace} onClose={close} /> : null}
      {asked?.what === "delete" ? <DeleteDialog theme={theme} workspace={asked.workspace} onClose={close} /> : null}
    </>
  );
}

function Card({
  theme,
  workspace,
  options,
  navigation,
  ask,
}: {
  theme: Theme;
  workspace: Workspace;
  options: Options | undefined;
  navigation: Navigation;
  ask(what: "access" | "disk" | "stop" | "delete"): void;
}) {
  const refresh = useRefresh();
  const { busy, error, run } = useAction();
  const host = useHosts().find((h) => h.serverId === workspace.serverID);
  const { name, phase, repository, cost } = workspace;
  const running = phase === "Running";
  const id = (what: string) => `kaw-${what}-${name}`;
  const stateColor = {
    Running: theme.colors.statusSuccess,
    Starting: theme.colors.statusWarning,
    Stopping: theme.colors.statusWarning,
    Error: theme.colors.statusDanger,
    Off: theme.colors.foregroundMuted,
  }[phase];

  const open = () =>
    run(async () => {
      const client = getPaseoClient(workspace.serverID);
      // The repository's folder, if the clone is there.
      const path = folder(workspace);
      const opened = await client.workspaces.open(path).catch(() => client.workspaces.open("/workspace"));
      // Paseo names it after the folder, which says nothing about which workspace it is. A name
      // the user gave stays.
      if (opened.name === opened.directory?.split("/").pop()) await opened.setTitle(name).catch(() => {});
      navigation?.openWorkspace({ serverId: workspace.serverID, workspaceId: opened.id });
    });
  const start = () =>
    run(async () => {
      await api.patch(name, { powerState: "On" });
      await refresh();
    });

  return (
    <SettingsCard testID={id("workspace")}>
      <View style={{ padding: 16, gap: 8 }}>
        <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 8 }}>
          <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.lg ?? 16, fontWeight: "600" }}>{name}</Text>
          <Text testID={id("state")} style={{ color: stateColor, fontSize: theme.fontSize?.base ?? 14, fontWeight: "500" }}>
            {stateLabel[phase]}
          </Text>
        </View>
        {repository ? <Note theme={theme}>{repository.url.replace(/^https:\/\/|\.git$/g, "") + (repository.ref ? ` (${repository.ref})` : "")}</Note> : null}
        {!running && workspace.message ? (
          <Note theme={theme} tone={phase === "Error" ? "danger" : "muted"} testID={id("message")}>
            {workspace.message}
          </Note>
        ) : null}
        <Note theme={theme} testID={id("details")}>
          {[cost ? `Model costs: ${costText(cost)}` : "", `Disk: ${sizeText(workspace.storage)}`].filter(Boolean).join(" · ")}
        </Note>
        {error ? (
          <Note theme={theme} tone="danger" testID={id("error")}>
            {error}
          </Note>
        ) : null}
        <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8, marginTop: 4 }}>
          {navigation ? (
            <Button theme={theme} testID={id("open")} kind="primary" label="Open" disabled={busy || !running || host?.status !== "online"} onPress={open} />
          ) : null}
          {workspace.powerState === "On" ? (
            <Button theme={theme} testID={id("stop")} label="Stop" disabled={busy} onPress={() => ask("stop")} />
          ) : (
            <Button theme={theme} testID={id("start")} label="Start" disabled={busy} onPress={start} />
          )}
          {options && (options.grants.length || workspace.grants.length) ? (
            <Button theme={theme} testID={id("access")} label="Access" disabled={busy} onPress={() => ask("access")} />
          ) : null}
          <Button theme={theme} testID={id("disk")} label="Add disk space" disabled={busy} onPress={() => ask("disk")} />
          <Button theme={theme} testID={id("delete")} kind="danger" label="Delete" disabled={busy} onPress={() => ask("delete")} />
        </View>
      </View>
    </SettingsCard>
  );
}
