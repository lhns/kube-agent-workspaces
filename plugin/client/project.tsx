// A new project's own page while its sandbox is set up, and what the Sandboxes screen shares
// with it.
import { useHosts, useWorkspaces, type PluginScreenProps } from "@getpaseo/plugin/client";
import { Loading, ScrollView } from "@getpaseo/plugin/client/ui";
import { useEffect, useState, useSyncExternalStore } from "react";
import { ActivityIndicator, View } from "react-native";
import { type Workspace } from "./api";
import { Button, message, Note, useAction, type Theme } from "./controls";
import { useOverview, useRefresh } from "./data";
import { folder, isDeleting, newProjects, newProjectsText, onGitHub, onNewProjects, setupText } from "./model";
import { failures, lendNavigation, open, store } from "./open";
import { SignInDialog } from "./signin/dialog";
import { accounts } from "./signin/signin";

type Navigation = NonNullable<PluginScreenProps["navigation"]>;

// Claude and Codex sign in at the composer (composer.tsx); GitHub isn't a model provider.
export const github = accounts.find((account) => account.id === "github")!;

// What Paseo knows of a sandbox: whether it is connected, and whether the repository is there.
export function useSandbox(workspace: Workspace) {
  const host = useHosts().find((h) => h.serverId === workspace.serverID);
  // The last start says whether it cloned. Cloned since, by signing in, shows in what Paseo knows
  // about the folder it has open: asking it that changes nothing.
  const directory = folder(workspace);
  const repositories = useWorkspaces({
    hosts: [workspace.serverID],
    where: (w) => w.directory === directory && w.projectKind === "git",
  });
  const running = workspace.phase === "Running";
  const missing = running && Boolean(workspace.repositoryMissing) && repositories.length === 0;
  return {
    running,
    online: host?.status === "online",
    missing,
    // Signing in to GitHub copies it in only from there.
    wantsGitHub: missing && onGitHub(workspace.repository?.url ?? ""),
  };
}

export function missingText(wantsGitHub: boolean): string {
  return wantsGitHub
    ? "The repository isn't in this sandbox yet. If it's private, sign in to GitHub to copy it in."
    : "The repository couldn't be copied into this sandbox at its last start.";
}

// `instead`: asked for in place of opening, so it opens once the repository is there.
export function GitHubDialog({
  theme,
  workspace,
  instead,
  navigation,
  onError,
  onClose,
}: {
  theme: Theme;
  workspace: Workspace;
  instead: boolean;
  navigation: Navigation | undefined;
  onError(error: string | null): void;
  onClose(): void;
}) {
  const refresh = useRefresh();
  return (
    <SignInDialog
      theme={theme}
      serverId={workspace.serverID}
      directory={folder(workspace)}
      name={workspace.name}
      account={github}
      costs={Boolean(workspace.cost)}
      alternative={
        instead && navigation
          ? {
              note: "The repository isn't here yet. Signing in copies it into the sandbox.",
              label: "Open without it",
              onPress: () => open(workspace, navigation),
            }
          : undefined
      }
      onDone={(complete) => {
        onClose();
        void refresh();
        if (instead && complete && navigation) {
          onError(null);
          void open(workspace, navigation).catch((error) => onError(message(error)));
        }
      }}
      onClose={onClose}
    />
  );
}

const nothingDeleting: ReadonlySet<string> = new Set();

export function ProjectScreen({ theme, layout, navigation, params, openScreen }: PluginScreenProps) {
  const page = { flex: 1, backgroundColor: theme.colors.surface0 };
  const name = params.name ?? "";
  if (layout.platform !== "web") {
    return (
      <View style={[page, { padding: 16 }]}>
        <Note theme={theme}>Open Paseo in your web browser to see how your project is doing.</Note>
      </View>
    );
  }
  return (
    <ScrollView style={page} contentContainerStyle={{ padding: layout.compact ? 16 : 24, flexGrow: 1, justifyContent: "center", alignItems: "center" }} testID="kaw-project">
      <View style={{ width: "100%", maxWidth: 480, gap: 12, alignItems: "center" }}>
        <Project theme={theme} name={name} navigation={navigation} sandboxes={() => openScreen({ screenId: "workspaces" })} />
      </View>
    </ScrollView>
  );
}

function Spinning({ theme, text }: { theme: Theme; text: string }) {
  return (
    <>
      <ActivityIndicator size="large" color={theme.colors.foregroundMuted} />
      <Note theme={theme} center tone="normal" testID="kaw-project-status">
        {text}
      </Note>
    </>
  );
}

function Project({ theme, name, navigation, sandboxes }: { theme: Theme; name: string; navigation: Navigation | undefined; sandboxes(): void }) {
  lendNavigation(navigation);
  const overview = useOverview(nothingDeleting);
  const refresh = useRefresh();
  // What was listed before may not know this sandbox yet.
  useEffect(() => void refresh(), [name]);
  useSyncExternalStore(onNewProjects, () => newProjectsText(store()));
  const waited = newProjects(store()).some((p) => p.name === name);
  const workspace = overview.data?.workspaces.find((w) => w.name === name);
  const leave = <Button theme={theme} testID="kaw-project-sandboxes" label="Go to Sandboxes" onPress={sandboxes} />;
  const stop = (text: string, tone: "normal" | "danger" = "normal") => (
    <>
      <Note theme={theme} center tone={tone} testID="kaw-project-status">
        {text}
      </Note>
      {leave}
    </>
  );

  if (!overview.data && overview.error) return stop(message(overview.error), "danger");
  if (!workspace) {
    if (waited) return <Spinning theme={theme} text={setupText(undefined)} />;
    if (!overview.data || overview.isFetching) return <Loading />;
    return stop(`There is no project named ${name} any more.`);
  }
  if (isDeleting(store(), workspace)) return stop("Deleting…");
  if (workspace.phase === "Error") {
    return (
      <>
        <Note theme={theme} center tone="danger" testID="kaw-project-status">
          The sandbox has a problem.
        </Note>
        {workspace.message ? <Note theme={theme} center>{workspace.message}</Note> : null}
        {leave}
      </>
    );
  }
  if (workspace.powerState === "Off") return stop("The sandbox is stopped. Start it on the Sandboxes screen.");
  if (workspace.phase !== "Running") {
    return (
      <>
        <Spinning theme={theme} text={setupText(workspace)} />
        {workspace.message ? (
          <Note theme={theme} center testID="kaw-project-message">
            {workspace.message}
          </Note>
        ) : null}
        <Note theme={theme} center>This can take a few minutes. You can leave this page: the project stays in the sidebar.</Note>
      </>
    );
  }
  return <Ready theme={theme} workspace={workspace} waited={waited} navigation={navigation} />;
}

// The sandbox runs.
function Ready({ theme, workspace, waited, navigation }: { theme: Theme; workspace: Workspace; waited: boolean; navigation: Navigation | undefined }) {
  const { online, missing, wantsGitHub } = useSandbox(workspace);
  const { busy, error, run } = useAction();
  const [signingIn, setSigningIn] = useState(false);
  const [openError, setOpenError] = useState<string | null>(null);
  const failed = error ?? openError ?? failures.get(workspace.name);
  const openButton = (label: string, kind: "primary" | "secondary") =>
    navigation ? (
      <Button theme={theme} testID="kaw-project-open" kind={kind} label={label} disabled={busy || !online} onPress={() => run(() => open(workspace, navigation))} />
    ) : null;

  let body;
  if (missing) {
    body = (
      <>
        <Note theme={theme} center tone="normal" testID="kaw-project-status">
          {missingText(wantsGitHub)}
        </Note>
        {wantsGitHub && navigation ? (
          <Button theme={theme} testID="kaw-project-signin" kind="primary" label="Sign in to GitHub" disabled={busy || !online} onPress={() => setSigningIn(true)} />
        ) : (
          openButton("Open without it", "primary")
        )}
      </>
    );
  } else if (waited && !failed) {
    body = <Spinning theme={theme} text={setupText(workspace)} />;
  } else {
    body = (
      <>
        <Note theme={theme} center tone="normal" testID="kaw-project-status">
          {failed ? "The project couldn't be opened." : "Your project is ready."}
        </Note>
        {openButton(failed ? "Try again" : "Open project", "primary")}
      </>
    );
  }
  return (
    <>
      {body}
      {failed ? (
        <Note theme={theme} center tone="danger" testID="kaw-project-error">
          {failed}
        </Note>
      ) : null}
      {signingIn ? (
        <GitHubDialog theme={theme} workspace={workspace} instead navigation={navigation} onError={setOpenError} onClose={() => setSigningIn(false)} />
      ) : null}
    </>
  );
}
