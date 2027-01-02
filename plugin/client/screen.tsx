import { useHosts, type PluginScreenProps } from "@getpaseo/plugin/client";
import { Loading, ScrollView, SettingsCard } from "@getpaseo/plugin/client/ui";
import { useEffect, useRef, useState, type ReactNode } from "react";
import { Text, View } from "react-native";
import type { Stored } from "../shared/projects";
import { useAccounts } from "./account/data";
import { ApiError, type Disk, type Options, type Setup, type Workspace } from "./api";
import { Button, message, Note, useAction, type Theme } from "./controls";
import { api, useOptions, useOverview, useProjectsState, useRefresh } from "./data";
import { AccessDialog, DeleteDialog, DeleteKeptDialog, DiskDialog, NewSandboxDialog, RestoreDialog, StopDialog } from "./dialogs";
import { shownMessage, costText, deletionSoon, deletionText, diskKey, isDeleting, pruneDeleting, repositoryText, sizeText, stateText } from "./model";
import { hasSheet, openAccounts, openNewProject, store } from "./open";
import { SetupOnCard } from "./setup/card";
import { useSetup } from "./setup/data";
import { ProjectRows } from "./project-rows";
import { missingText, useMissingRepository } from "./repository";

type Navigation = PluginScreenProps["navigation"];
type Action = "access" | "disk" | "stop" | "delete";
type Asked =
  | { what: Action; workspace: Workspace }
  | { what: "new" }
  | { what: "kept" | "restore"; disk: Disk }
  | null;

export function WorkspacesScreen({ theme, layout, navigation, params }: PluginScreenProps) {
  const page = { flex: 1, backgroundColor: theme.colors.surface0 };
  // The API is on the origin of the web app; the desktop and phone apps have none.
  if (layout.platform !== "web") {
    return (
      <View style={[page, { padding: 16 }]}>
        <Note theme={theme}>Open Paseo in your web browser to manage your sandboxes.</Note>
      </View>
    );
  }
  return (
    <ScrollView style={page} contentContainerStyle={{ padding: layout.compact ? 12 : 24, alignItems: "center" }} testID="kaw-screen">
      <View style={{ width: "100%", maxWidth: 720, gap: 16 }}>
        <Workspaces theme={theme} navigation={navigation} show={params.show} at={params.at} />
      </View>
    </ScrollView>
  );
}

function Workspaces({ theme, navigation, show, at }: { theme: Theme; navigation: Navigation; show: string | undefined; at: string | undefined }) {
  // Disks asked to be deleted: they stay listed until they are gone.
  const [deleting, setDeleting] = useState<ReadonlySet<string>>(new Set());
  const overview = useOverview(deleting);
  const options = useOptions();
  const accounts = useAccounts();
  // None with a gateway from before it: then there is no switch.
  const setup = useSetup(true).data;
  const [asked, setAsked] = useState<Asked>(null);
  const close = () => setAsked(null);
  const projects = useProjectsState().data;
  const listed = overview.data?.workspaces;
  useEffect(() => {
    if (listed) pruneDeleting(store(), listed);
  }, [listed]);
  const signedOut = overview.error instanceof ApiError && overview.error.signedOut;
  const failed = overview.error ? message(overview.error) : null;
  const problem = failed ? (
    <Note theme={theme} tone="danger" testID="kaw-error">
      {failed}
    </Note>
  ) : null;

  if (!overview.data) {
    if (overview.isPending) return <Loading />;
    return (
      <View style={{ gap: 12, alignItems: "flex-start" }}>
        {problem}
        {signedOut ? null : <Button testID="kaw-retry" label="Try again" onPress={() => void overview.refetch()} />}
      </View>
    );
  }

  const { me, workspaces, disks } = overview.data;
  // A restored disk can stay listed for a moment. A sandbox with a problem hasn't taken it.
  const kept = disks.filter((disk) => !workspaces.some((w) => w.name === disk.name && w.phase !== "Error"));
  const newButton = (kind: "primary" | "secondary") => (
    <Button testID="kaw-new" kind={kind} label="New sandbox" onPress={() => setAsked({ what: "new" })} />
  );
  const accountsButton = accounts.data?.enabled ? (
    <Button testID="kaw-to-accounts" label="Accounts" onPress={openAccounts} />
  ) : null;
  return (
    <>
      {problem}
      {workspaces.length === 0 ? (
        // Before there is a project: only what to do first.
        <View testID="kaw-empty" style={{ alignItems: "center", gap: 12, paddingVertical: 48 }}>
          <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.lg ?? 16, fontWeight: "600" }}>Start your first project</Text>
          <Note theme={theme}>Agents work on it in their own safe machine.</Note>
          {hasSheet() ? <Button testID="kaw-new-project" kind="primary" label="New project" onPress={() => openNewProject()} /> : null}
          {newButton(hasSheet() ? "secondary" : "primary")}
          {accountsButton}
        </View>
      ) : (
        <>
          <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 12 }}>
            <View style={{ flexShrink: 1 }}>
              {me.cost ? (
                <Note theme={theme} tone="normal" testID="kaw-month">
                  {`Model costs this month: ${costText(me.cost)}`}
                </Note>
              ) : null}
            </View>
            <View style={{ flexDirection: "row", gap: 8 }}>
              {accountsButton}
              {newButton("primary")}
            </View>
          </View>
          <Note theme={theme} testID="kaw-about">
            A sandbox is an isolated machine. Its projects share its files, access, disk, Git accounts and cost limit.
          </Note>
        </>
      )}
      {workspaces.map((workspace) =>
        // Still listed for a while after it was deleted.
        isDeleting(store(), workspace) ? (
          <SettingsCard key={workspace.name} testID={`kaw-workspace-${workspace.name}`}>
            <View style={{ flexDirection: "row", flexWrap: "wrap", justifyContent: "space-between", gap: 8, padding: 16 }}>
              <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.lg ?? 16, fontWeight: "600" }}>{workspace.name}</Text>
              <Note theme={theme} testID={`kaw-state-${workspace.name}`}>
                Deleting…
              </Note>
            </View>
          </SettingsCard>
        ) : (
          <Shown key={workspace.name} theme={theme} at={show === workspace.name ? at : undefined}>
            <Card
              theme={theme}
              workspace={workspace}
              options={options.data}
              projects={projects}
              setup={setup}
              navigation={navigation}
              ask={(what) => setAsked({ what, workspace })}
            />
          </Shown>
        ),
      )}
      {kept.length ? (
        <KeptDisks
          theme={theme}
          disks={kept}
          deleting={deleting}
          restore={(disk) => setAsked({ what: "restore", disk })}
          remove={(disk) => setAsked({ what: "kept", disk })}
        />
      ) : null}
      {asked?.what === "restore" ? <RestoreDialog theme={theme} disk={asked.disk} onClose={close} /> : null}
      {asked?.what === "kept" ? (
        <DeleteKeptDialog theme={theme} disk={asked.disk} onDeleted={() => setDeleting((keys) => new Set(keys).add(diskKey(asked.disk)))} onClose={close} />
      ) : null}
      {asked?.what === "new" ? <NewSandboxDialog theme={theme} workspaces={workspaces} disks={kept} onClose={close} /> : null}
      {asked?.what === "access" && options.data ? <AccessDialog theme={theme} workspace={asked.workspace} options={options.data} onClose={close} /> : null}
      {asked?.what === "disk" ? <DiskDialog theme={theme} workspace={asked.workspace} onClose={close} /> : null}
      {asked?.what === "stop" ? <StopDialog theme={theme} workspace={asked.workspace} onClose={close} /> : null}
      {asked?.what === "delete" ? <DeleteDialog theme={theme} workspace={asked.workspace} onClose={close} /> : null}
    </>
  );
}

// The card the Hosts menu leads to: brought into view and marked for a moment. `at`: when it was
// asked for, or undefined for every other card.
function Shown({ theme, at, children }: { theme: Theme; at: string | undefined; children: ReactNode }) {
  const view = useRef<View>(null);
  const [marked, setMarked] = useState(false);
  useEffect(() => {
    if (!at) return;
    // In the web app the view is its element.
    (view.current as unknown as { scrollIntoView?(options: object): void } | null)?.scrollIntoView?.({ block: "nearest" });
    setMarked(true);
    const timer = setTimeout(() => setMarked(false), 2000);
    return () => clearTimeout(timer);
  }, [at]);
  return (
    <View ref={view} testID={marked ? "kaw-shown" : undefined} style={{ borderWidth: 2, margin: -2, borderRadius: 10, borderColor: marked ? theme.colors.accent : "transparent" }}>
      {children}
    </View>
  );
}

function Card({
  theme,
  workspace,
  options,
  projects,
  setup,
  navigation,
  ask,
}: {
  theme: Theme;
  workspace: Workspace;
  options: Options | undefined;
  projects: Pick<Stored, "pending" | "known"> | undefined;
  setup: Setup | undefined;
  navigation: Navigation;
  ask(what: Action): void;
}) {
  const refresh = useRefresh();
  const { busy, error, run } = useAction();
  const { name, phase, cost, serverID } = workspace;
  const missing = useMissingRepository(workspace);
  const online = useHosts().find((h) => h.serverId === serverID)?.status === "online";
  const running = phase === "Running" && workspace.powerState === "On";
  const [more, setMore] = useState(false);
  const id = (what: string) => `kaw-${what}-${name}`;
  const stateColor = workspace.waitsForRoom ? theme.colors.statusWarning : {
    Running: theme.colors.statusSuccess,
    Starting: theme.colors.statusWarning,
    Stopping: theme.colors.statusWarning,
    Error: theme.colors.statusDanger,
    Off: theme.colors.foregroundMuted,
  }[phase];

  const start = () =>
    run(async () => {
      await api.patch(name, { powerState: "On" });
      await refresh();
    });

  const switched = setup && workspace.useSetup !== undefined ? setup : undefined;
  return (
    <SettingsCard testID={id("workspace")}>
      {/* Without the switch the buttons follow as they always did. */}
      <View style={{ padding: 16, paddingBottom: switched ? 12 : 8, gap: 8 }}>
        <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 8 }}>
          <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.lg ?? 16, fontWeight: "600" }}>{name}</Text>
          <Text testID={id("state")} style={{ color: stateColor, fontSize: theme.fontSize?.base ?? 14, fontWeight: "500" }}>
            {stateText(workspace)}
          </Text>
        </View>
        <ProjectRows
          theme={theme}
          workspace={workspace}
          on={running && online}
          known={projects?.known[serverID]}
          pending={projects?.pending.filter((p) => p.serverID === serverID && p.state !== "done") ?? []}
          navigation={navigation}
        />
        {shownMessage(workspace.message ?? "") ? (
          <Note theme={theme} tone={phase === "Error" ? "danger" : "muted"} testID={id("message")}>
            {shownMessage(workspace.message ?? "")}
          </Note>
        ) : null}
        <Note theme={theme} testID={id("details")}>
          {[cost ? `Model costs: ${costText(cost)}` : "", `Disk: ${sizeText(workspace.storage)}`].filter(Boolean).join(" · ")}
        </Note>
        {missing ? (
          <Note theme={theme} tone="normal" testID={id("missing")}>
            {missingText}
          </Note>
        ) : null}
        {error ? (
          <Note theme={theme} tone="danger" testID={id("error")}>
            {error}
          </Note>
        ) : null}
      </View>
      {switched ? <SetupOnCard theme={theme} workspace={workspace} setup={switched} onDisk={() => ask("disk")} /> : null}
      <View style={{ paddingHorizontal: 16, paddingBottom: 16, gap: 8 }}>
        <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8, marginTop: 4 }}>
          {workspace.powerState !== "On" ? <Button testID={id("start")} kind="primary" label="Start" disabled={busy} onPress={start} /> : null}
          {hasSheet() && phase !== "Error" ? (
            <Button testID={id("add")} label="Add project" disabled={busy} onPress={() => openNewProject(serverID)} />
          ) : null}
          {workspace.powerState === "On" ? <Button testID={id("stop")} label="Stop" disabled={busy} onPress={() => ask("stop")} /> : null}
          <Button testID={id("more")} label={more ? "Less" : "More"} onPress={() => setMore(!more)} />
        </View>
        {more ? (
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
            <Button testID={id("access")} label="Access" disabled={busy || !options} onPress={() => ask("access")} />
            <Button testID={id("disk")} label="Add disk space" disabled={busy} onPress={() => ask("disk")} />
            <Button testID={id("delete")} kind="remove" label="Delete" disabled={busy} onPress={() => ask("delete")} />
          </View>
        ) : null}
      </View>
    </SettingsCard>
  );
}

function KeptDisks({
  theme,
  disks,
  deleting,
  restore,
  remove,
}: {
  theme: Theme;
  disks: Disk[];
  deleting: ReadonlySet<string>;
  restore(disk: Disk): void;
  remove(disk: Disk): void;
}) {
  return (
    <View testID="kaw-kept" style={{ gap: 8, marginTop: 8 }}>
      <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.lg ?? 16, fontWeight: "600" }}>Deleted sandboxes</Text>
      <Note theme={theme}>Their files are kept, so that you can restore them.</Note>
      <SettingsCard>
        {disks.map((disk) => (
          <View
            key={diskKey(disk)}
            testID={`kaw-kept-${disk.name}`}
            style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 8, padding: 16 }}
          >
            <View style={{ flexGrow: 1, flexShrink: 1, flexBasis: 220, gap: 4 }}>
              <Note theme={theme} tone="normal">
                {disk.name}
              </Note>
              <Note theme={theme}>{[disk.repository ? repositoryText(disk.repository) : "", sizeText(disk.storage)].filter(Boolean).join(" · ")}</Note>
              {disk.deletesAt && !deleting.has(diskKey(disk)) ? (
                <Note theme={theme} tone={deletionSoon(disk.deletesAt) ? "warning" : "muted"} testID={`kaw-kept-until-${disk.name}`}>
                  {deletionText(disk.deletesAt)}
                </Note>
              ) : null}
            </View>
            {deleting.has(diskKey(disk)) ? (
              <Note theme={theme} testID={`kaw-kept-deleting-${disk.name}`}>
                Deleting…
              </Note>
            ) : (
              <View style={{ flexDirection: "row", gap: 8 }}>
                <Button testID={`kaw-kept-restore-${disk.name}`} label="Restore" onPress={() => restore(disk)} />
                <Button testID={`kaw-kept-delete-${disk.name}`} kind="remove" label="Delete" onPress={() => remove(disk)} />
              </View>
            )}
          </View>
        ))}
      </SettingsCard>
    </View>
  );
}
