import { type PluginScreenProps } from "@getpaseo/plugin/client";
import { Loading, ScrollView, SettingsCard } from "@getpaseo/plugin/client/ui";
import { useEffect, useState, useSyncExternalStore } from "react";
import { Text, View } from "react-native";
import { useAccounts } from "./account/data";
import { ApiError, type Disk, type Options, type Workspace } from "./api";
import { Button, message, Note, useAction, type Theme } from "./controls";
import { api, useOptions, useOverview, useRefresh } from "./data";
import { AccessDialog, CreateDialog, DeleteDialog, DeleteKeptDialog, DiskDialog, RestoreDialog, StopDialog } from "./dialogs";
import { addNewProject, cardMessage, costText, diskKey, isDeleting, isRecent, newProjects, newProjectsText, onNewProjects, pruneDeleting, pruneProjects, repositoryText, sizeText, stateLabel, stayed, type NewProject } from "./model";
import { failures, holdOpening, lendNavigation, open, store } from "./open";
import { GitHubDialog, github, missingText, useSandbox } from "./project";

type Navigation = PluginScreenProps["navigation"];
type Action = "access" | "disk" | "stop" | "delete";
type Asked =
  | { what: Action; workspace: Workspace }
  | { what: "signin"; workspace: Workspace; instead?: boolean }
  | { what: "create" }
  | { what: "kept"; disk: Disk }
  // `page`: asked for while creating a project, so its page follows.
  | { what: "restore"; disk: Disk; page?: boolean }
  | null;

export function WorkspacesScreen({ theme, layout, navigation, params, openScreen }: PluginScreenProps) {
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
        <Workspaces theme={theme} navigation={navigation} params={params} openScreen={openScreen} />
      </View>
    </ScrollView>
  );
}

// `params.new` changes each time something else in Paseo asks for a new sandbox. `params.delete`
// is the server ID of a sandbox whose project is to be removed, `params.asked` when that was.
function Workspaces({
  theme,
  navigation,
  params,
  openScreen,
}: {
  theme: Theme;
  navigation: Navigation;
  params: PluginScreenProps["params"];
  openScreen: PluginScreenProps["openScreen"];
}) {
  lendNavigation(navigation);
  // Disks asked to be deleted: they stay listed until they are gone.
  const [deleting, setDeleting] = useState<ReadonlySet<string>>(new Set());
  const overview = useOverview(deleting);
  const options = useOptions();
  const accounts = useAccounts();
  const [asked, setAsked] = useState<Asked>(null);
  const close = () => setAsked(null);
  const [openError, setOpenError] = useState<string | null>(null);
  useEffect(() => {
    if (isRecent(params.new, Date.now())) setAsked({ what: "create" });
  }, [params.new]);
  useEffect(() => {
    if (!params.delete || !isRecent(params.asked, Date.now())) return;
    setOpenError(null);
    // Asked anew: the list shown may be from before the sandbox.
    void api.workspaces().then(
      (list) => {
        const workspace = list.find((w) => w.serverID === params.delete);
        if (workspace) setAsked({ what: "delete", workspace });
        else setOpenError("This project isn't in one of your sandboxes, so it can't be removed here.");
      },
      (error) => setOpenError(message(error)),
    );
  }, [params.delete, params.asked]);
  // A dialog the user is in is not pulled away from under them.
  useEffect(() => (asked ? holdOpening() : undefined), [asked !== null]);
  useSyncExternalStore(onNewProjects, () => newProjectsText(store()));
  const listed = overview.data?.workspaces;
  useEffect(() => {
    if (!listed) return;
    pruneProjects(store(), listed);
    pruneDeleting(store(), listed);
  }, [listed]);
  const created = (workspace: Workspace) => {
    failures.delete(workspace.name);
    addNewProject(store(), workspace, Date.now());
  };
  // Creating is done with once the server took it: the rest is watched on the project's page.
  const toPage = (workspace: Workspace) => {
    created(workspace);
    close();
    openScreen({ screenId: "project", params: { name: workspace.name } });
  };
  const signedOut = overview.error instanceof ApiError && overview.error.signedOut;
  const failed = overview.error ? message(overview.error) : openError;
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
        {signedOut ? null : <Button theme={theme} testID="kaw-retry" label="Try again" onPress={() => void overview.refetch()} />}
      </View>
    );
  }

  const { me, workspaces, disks } = overview.data;
  const fresh = newProjects(store());
  // A restored disk can stay listed for a moment. A sandbox with a problem hasn't taken it.
  const kept = disks.filter((disk) => !workspaces.some((w) => w.name === disk.name && w.phase !== "Error"));
  const newButton = <Button theme={theme} testID="kaw-new" kind="primary" label="New project" onPress={() => setAsked({ what: "create" })} />;
  const accountsButton = accounts.data?.enabled ? (
    <Button theme={theme} testID="kaw-to-accounts" label="Accounts" onPress={() => openScreen({ screenId: "accounts" })} />
  ) : null;
  return (
    <>
      {problem}
      {workspaces.length === 0 ? (
        // Before there is a project: only what to do first.
        <View testID="kaw-empty" style={{ alignItems: "center", gap: 12, paddingVertical: 48 }}>
          <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.lg ?? 16, fontWeight: "600" }}>Start your first project</Text>
          <Note theme={theme}>Agents work on it in their own safe machine.</Note>
          {newButton}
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
              {newButton}
            </View>
          </View>
          <Note theme={theme} testID="kaw-about">
            A sandbox is an isolated machine for one project. Its sign-ins, files and costs are its own.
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
          <Card
            key={workspace.name}
            theme={theme}
            workspace={workspace}
            options={options.data}
            navigation={navigation}
            fresh={fresh.find((p) => p.name === workspace.name)}
            ask={(what) => setAsked({ what, workspace })}
            signIn={(instead = false) => setAsked({ what: "signin", workspace, instead })}
          />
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
      {asked?.what === "signin" ? (
        <GitHubDialog theme={theme} workspace={asked.workspace} instead={Boolean(asked.instead)} navigation={navigation} onError={setOpenError} onClose={close} />
      ) : null}
      {asked?.what === "restore" ? <RestoreDialog theme={theme} disk={asked.disk} onCreated={asked.page ? toPage : created} onClose={close} /> : null}
      {asked?.what === "kept" ? (
        <DeleteKeptDialog theme={theme} disk={asked.disk} onDeleted={() => setDeleting((keys) => new Set(keys).add(diskKey(asked.disk)))} onClose={close} />
      ) : null}
      {asked?.what === "create" ? (
        <CreateDialog
          theme={theme}
          disks={kept}
          onCreated={toPage}
          onRestore={(disk) => setAsked({ what: "restore", disk, page: true })}
          onClose={close}
        />
      ) : null}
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
  fresh,
  ask,
  signIn,
}: {
  theme: Theme;
  workspace: Workspace;
  options: Options | undefined;
  navigation: Navigation;
  // Set while the project of a sandbox created here is still to be opened.
  fresh: NewProject | undefined;
  ask(what: Action): void;
  // Signs in to GitHub. instead: asked for in place of opening.
  signIn(instead?: boolean): void;
}) {
  const refresh = useRefresh();
  const { busy, error, run } = useAction();
  const { name, phase, repository, cost } = workspace;
  const { running, online, missing, wantsGitHub } = useSandbox(workspace);
  const settingUp = fresh && workspace.powerState === "On" && phase !== "Error" && !missing;
  const openError = failures.get(name);
  const [more, setMore] = useState(false);
  const id = (what: string) => `kaw-${what}-${name}`;
  const stateColor = {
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

  return (
    <SettingsCard testID={id("workspace")}>
      <View style={{ padding: 16, gap: 8 }}>
        <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", justifyContent: "space-between", gap: 8 }}>
          <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.lg ?? 16, fontWeight: "600" }}>{name}</Text>
          <Text testID={id("state")} style={{ color: stateColor, fontSize: theme.fontSize?.base ?? 14, fontWeight: "500" }}>
            {stateLabel[phase]}
          </Text>
        </View>
        {repository ? <Note theme={theme}>{repositoryText(repository)}</Note> : null}
        {cardMessage(workspace.message ?? "") ? (
          <Note theme={theme} tone={phase === "Error" ? "danger" : "muted"} testID={id("message")}>
            {cardMessage(workspace.message ?? "")}
          </Note>
        ) : null}
        <Note theme={theme} testID={id("details")}>
          {[cost ? `Model costs: ${costText(cost)}` : "", `Disk: ${sizeText(workspace.storage)}`].filter(Boolean).join(" · ")}
        </Note>
        {missing ? (
          <Note theme={theme} tone="normal" testID={id("missing")}>
            {missingText(wantsGitHub)}
          </Note>
        ) : settingUp ? (
          <Note theme={theme} tone="normal" testID={id("setup")}>
            {stayed(fresh, Date.now())
              ? "Setting up the project. It opens by itself when it's ready."
              : "Setting up the project. It appears in the sidebar when it's ready."}
          </Note>
        ) : null}
        {error ?? openError ? (
          <Note theme={theme} tone="danger" testID={id("error")}>
            {(error ?? openError)!}
          </Note>
        ) : null}
        <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8, marginTop: 4 }}>
          {workspace.powerState !== "On" ? (
            <Button theme={theme} testID={id("start")} kind="primary" label="Start" disabled={busy} onPress={start} />
          ) : navigation && wantsGitHub ? (
            <Button theme={theme} testID={id("open")} kind="primary" label="Sign in to GitHub" disabled={busy || !online} onPress={() => signIn(true)} />
          ) : navigation ? (
            <Button theme={theme} testID={id("open")} kind="primary" label="Open" disabled={busy || !running || !online} onPress={() => run(() => open(workspace, navigation))} />
          ) : null}
          <Button theme={theme} testID={id("more")} label={more ? "Less" : "More"} onPress={() => setMore(!more)} />
        </View>
        {running && navigation && !wantsGitHub ? (
          <View testID={id("accounts")} style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 8 }}>
            <Note theme={theme}>Accounts:</Note>
            <Button theme={theme} small testID={id("signin-github")} label={github.label} accessibilityLabel={`Sign in to ${github.label}`} disabled={busy || !online} onPress={() => signIn()} />
          </View>
        ) : null}
        {more ? (
          <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
            {workspace.powerState === "On" ? <Button theme={theme} testID={id("stop")} label="Stop" disabled={busy} onPress={() => ask("stop")} /> : null}
            {options && (options.grants.length || workspace.grants.length) ? (
              <Button theme={theme} testID={id("access")} label="Access" disabled={busy} onPress={() => ask("access")} />
            ) : null}
            <Button theme={theme} testID={id("disk")} label="Add disk space" disabled={busy} onPress={() => ask("disk")} />
            <Button theme={theme} testID={id("delete")} kind="danger" label="Delete" disabled={busy} onPress={() => ask("delete")} />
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
      <Text style={{ color: theme.colors.foreground, fontSize: theme.fontSize?.lg ?? 16, fontWeight: "600" }}>Kept disks</Text>
      <Note theme={theme}>The files of deleted sandboxes.</Note>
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
            </View>
            {deleting.has(diskKey(disk)) ? (
              <Note theme={theme} testID={`kaw-kept-deleting-${disk.name}`}>
                Deleting…
              </Note>
            ) : (
              <View style={{ flexDirection: "row", gap: 8 }}>
                <Button theme={theme} testID={`kaw-kept-restore-${disk.name}`} label="Restore" onPress={() => restore(disk)} />
                <Button theme={theme} testID={`kaw-kept-delete-${disk.name}`} kind="danger" label="Delete" onPress={() => remove(disk)} />
              </View>
            )}
          </View>
        ))}
      </SettingsCard>
    </View>
  );
}
