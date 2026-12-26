// A new project's own page while it is set up.
import { useHosts, type PluginScreenProps } from "@getpaseo/plugin/client";
import { Loading, ScrollView, SettingsCard, SettingsSelect } from "@getpaseo/plugin/client/ui";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useState } from "react";
import { ActivityIndicator, View } from "react-native";
import { projectsForget, projectsRetry, type Pending } from "../shared/projects";
import { useAccounts, useRefreshAccounts } from "./account/data";
import { AddGitAccountDialog, NewTokenDialog } from "./account/git";
import { pendingSignIn } from "./account/model";
import { AccountSignIn } from "./account/sign-in";
import type { GitAccount, Workspace } from "./api";
import { Button, message, Note, useAction, type Theme } from "./controls";
import { api, useOverview, useProjectsState, useRefresh, useServer } from "./data";
import { accountsOn, heldAccount, isDeleting, isOpen, privateText, serverOf, shownMessage, startingMessage, withAccount } from "./model";
import { compose, place, store } from "./open";

const nothingDeleting: ReadonlySet<string> = new Set();

export function ProjectScreen({ theme, layout, params, openScreen }: PluginScreenProps) {
  const page = { flex: 1, backgroundColor: theme.colors.surface0 };
  if (layout.platform !== "web") {
    return (
      <View style={[page, { padding: 16 }]}>
        <Note theme={theme}>Open Paseo in your web browser to see how your project is doing.</Note>
      </View>
    );
  }
  const id = params.id ?? "";
  return (
    <ScrollView style={page} contentContainerStyle={{ padding: layout.compact ? 16 : 24, flexGrow: 1, justifyContent: "center", alignItems: "center" }} testID="kaw-project">
      <View style={{ width: "100%", maxWidth: 480, gap: 12, alignItems: "center" }}>
        <Project key={id} theme={theme} id={id} sandboxes={() => openScreen({ screenId: "workspaces" })} />
      </View>
    </ScrollView>
  );
}

function Status({ theme, spinning, tone = "normal", children }: { theme: Theme; spinning?: boolean; tone?: "normal" | "danger"; children: string }) {
  return (
    <>
      {spinning ? <ActivityIndicator size="large" color={theme.colors.foregroundMuted} /> : null}
      <Note theme={theme} center tone={tone} testID="kaw-project-status">
        {children}
      </Note>
    </>
  );
}

const later = "You can leave this page: the project stays in the sidebar.";

function Project({ theme, id, sandboxes }: { theme: Theme; id: string; sandboxes(): void }) {
  const overview = useOverview(nothingDeleting);
  const projects = useProjectsState(2000);
  const refresh = useRefresh();
  // What was listed before may not know this project yet.
  useEffect(() => void refresh(), [id]);
  const retry = useServer(projectsRetry);
  const forget = useServer(projectsForget);
  const { busy, error, run } = useAction();
  const accounts = useAccounts().data?.git;
  const refreshAccounts = useRefreshAccounts();
  const entry = projects.data?.pending.find((p) => p.id === id);
  const workspace = overview.data?.workspaces.find((w) => w.serverID === entry?.serverID);
  // Why a server couldn't be reached; without an answer the plain text stays.
  const reason = useQuery({
    queryKey: ["git-check", entry?.url],
    queryFn: () => api.checkGit(entry!.url!),
    enabled: entry?.state === "failed" && entry.failure?.code === "unreachable" && Boolean(entry.url),
    retry: false,
  }).data;

  const button = (testID: string, label: string, onPress: () => void, kind: "primary" | "secondary" = "secondary") => (
    <Button testID={testID} kind={kind} label={label} disabled={busy} onPress={onPress} />
  );
  const leave = button("kaw-project-sandboxes", "Go to Sandboxes", sandboxes);
  const again = (kind?: Pending["kind"]) =>
    run(async () => {
      await retry({ id, ...(kind ? { kind } : {}) });
      await refresh();
    });

  const problem = projects.error ?? (overview.data ? null : overview.error);
  if (problem && !entry) {
    return (
      <>
        <Status theme={theme} tone="danger">
          {message(problem)}
        </Status>
        {leave}
      </>
    );
  }
  // The list from before this page was opened may not have the project.
  if (!entry && (!projects.data || projects.isFetching)) return <Loading />;
  if (!entry) {
    return (
      <>
        <Status theme={theme}>This project is no longer being set up. If it is ready, it is in the sidebar.</Status>
        {leave}
      </>
    );
  }
  if (workspace && isDeleting(store(), workspace)) {
    return (
      <>
        <Status theme={theme}>Its sandbox is being deleted.</Status>
        {leave}
      </>
    );
  }
  const { sandbox, state } = entry;
  if (workspace?.phase === "Error") {
    return (
      <>
        <Status theme={theme} tone="danger">{`The sandbox ${sandbox} has a problem.`}</Status>
        {shownMessage(workspace.message) ? <Note theme={theme} center>{shownMessage(workspace.message)}</Note> : null}
        {leave}
      </>
    );
  }
  const failed = error ? (
    <Note theme={theme} center tone="danger" testID="kaw-project-error">
      {error}
    </Note>
  ) : null;
  if (state === "waiting" && workspace?.powerState === "Off" && workspace.phase !== "Starting") {
    return (
      <>
        <Status theme={theme}>{`The sandbox ${sandbox} is stopped.`}</Status>
        {button(
          "kaw-project-start",
          "Start",
          () =>
            run(async () => {
              await api.patch(sandbox, { powerState: "On" });
              await refresh();
            }),
          "primary",
        )}
        {failed}
      </>
    );
  }
  if (state === "waiting" && workspace?.waitsForRoom) {
    return (
      <>
        <Status theme={theme}>{`The sandbox ${sandbox} is waiting for room.`}</Status>
        <Note theme={theme} center testID="kaw-project-message">
          {shownMessage(workspace.message)}
        </Note>
        <Note theme={theme} center>{`It starts by itself once there is room. ${later}`}</Note>
        {button("kaw-project-sandboxes", "Go to Sandboxes", sandboxes, "primary")}
      </>
    );
  }
  if (state === "waiting") {
    return (
      <>
        <Status theme={theme} spinning>{`Starting the sandbox ${sandbox}…`}</Status>
        {startingMessage(workspace?.message ?? "") ? (
          <Note theme={theme} center testID="kaw-project-message">
            {startingMessage(workspace?.message ?? "")}
          </Note>
        ) : null}
        <Note theme={theme} center>{`This can take a few minutes. ${later}`}</Note>
      </>
    );
  }
  if (state === "working") {
    return entry.kind === "clone" ? (
      <>
        <Status theme={theme} spinning>
          Copying the code…
        </Status>
        <Note theme={theme} center>
          {later}
        </Note>
      </>
    ) : (
      <Status theme={theme} spinning>
        Creating the project…
      </Status>
    );
  }
  if (state === "done") return <Done theme={theme} entry={entry} />;

  // From the typed address, never from what the sandbox said.
  const host = (entry.url && serverOf(entry.url)) || "";
  const held = workspace && heldAccount(accounts?.accounts ?? [], workspace, host);
  const open = Boolean(workspace && (held || isOpen(workspace, host)));
  let code = entry.failure?.code ?? "other";
  // Open already: the 403 came from the server itself, which wants a login. "private" is from a
  // project that failed before Git accounts.
  if (code === "private" || (code === "blocked" && open)) code = "signin";
  const needed = accounts ? `${sandbox} needs an account on ${host}` : `the address needs a login`;
  const text = {
    signin: held
      ? `${host} didn't accept ${held.login} for this repository.`
      : `The code couldn't be copied. If the repository is private, ${needed}.`,
    blocked: `${sandbox} may not connect to ${host} yet.`,
    unreachable: reason?.state === "private" ? privateText(host) : `${host} can't be reached.`,
    notfound: "There is no repository at this address, or your account may not see it.",
    exists: `${sandbox} already has a folder named ${entry.folder}, maybe from a project you removed.`,
    timeout: "Copying took longer than 5 minutes and was stopped.",
    other: "The project couldn't be created.",
  }[code as Exclude<typeof code, "private">];
  return (
    <>
      <Status theme={theme}>{text}</Status>
      {code === "notfound" && entry.url ? <Note theme={theme} center>{entry.url}</Note> : null}
      {code === "other" && entry.failure?.text ? <Note theme={theme} center>{entry.failure.text}</Note> : null}
      {code === "signin" && accounts && workspace && host ? (
        <AccountWanted
          theme={theme}
          accounts={accounts}
          workspace={workspace}
          host={host}
          held={held}
          busy={busy}
          allow={(account) =>
            run(async () => {
              await api.patch(sandbox, { gitAccounts: withAccount(accounts.accounts, workspace.gitAccounts ?? [], account) });
              await retry({ id, accessChanged: true });
              await refresh();
            })
          }
          changed={() => void refreshAccounts()}
        />
      ) : null}
      {code === "exists" ? button("kaw-project-use", "Use that folder", () => again("existing"), "primary") : null}
      {code === "blocked"
        ? button(
            "kaw-project-allow",
            `Open ${host} and try again`,
            () =>
              run(async () => {
                if (!workspace) return;
                await api.patch(sandbox, { gitServers: [...(workspace.gitServers ?? []), host] });
                await retry({ id, accessChanged: true });
                await refresh();
              }),
            "primary",
          )
        : null}
      {code === "exists" || code === "blocked" ? null : button("kaw-project-retry", "Try again", () => again(), code === "signin" ? "secondary" : "primary")}
      {button("kaw-project-remove", "Remove from list", () =>
        run(async () => {
          await forget({ id });
          await refresh();
          sandboxes();
        }),
      )}
      {failed}
    </>
  );
}

// What helps where a server wants a login: an account for the sandbox, adding one, or a new token
// for the one it has.
function AccountWanted({
  theme,
  accounts,
  workspace,
  host,
  held,
  busy,
  allow,
  changed,
}: {
  theme: Theme;
  accounts: { signIn: boolean; accounts: GitAccount[] };
  workspace: Workspace;
  host: string;
  held: GitAccount | undefined;
  busy: boolean;
  allow(account: GitAccount): void;
  changed(): void;
}) {
  const at = `project-${workspace.serverID}`;
  // A sign-in under way when the page went comes back.
  const [dialog, setDialog] = useState<"add" | "renew" | null>(() => {
    const left = pendingSignIn(store(), at);
    return left ? (left.account ? "renew" : "add") : null;
  });
  const [chosen, setChosen] = useState("");
  const there = accountsOn(accounts.accounts, host);
  const account = there.find((a) => a.id === chosen) ?? there[0];
  const close = () => {
    setDialog(null);
    changed();
  };
  const signsIn = Boolean(held && !held.pasted && accounts.signIn);
  return (
    <>
      {held ? (
        <Button testID="kaw-project-renew" kind="primary" label={signsIn ? "Sign in again" : "Replace token"} disabled={busy} onPress={() => setDialog("renew")} />
      ) : account ? (
        <>
          {there.length > 1 ? (
            <View style={{ alignSelf: "stretch" }}>
              <SettingsCard>
                <SettingsSelect testID="kaw-project-account" label="Git account" value={account.id} options={there.map((a) => ({ label: a.login, value: a.id }))} onValueChange={setChosen} />
              </SettingsCard>
            </View>
          ) : null}
          <Button testID="kaw-project-use-account" kind="primary" label="Allow and try again" disabled={busy} onPress={() => allow(account)} />
        </>
      ) : (
        <Button testID="kaw-project-add-account" kind="primary" label="Add Git account" disabled={busy} onPress={() => setDialog("add")} />
      )}
      {dialog === "add" ? <AddGitAccountDialog theme={theme} signIn={accounts.signIn} at={at} host={host} onClose={close} /> : null}
      {dialog === "renew" && held ? (
        signsIn ? (
          <AccountSignIn theme={theme} pending={{ at, provider: "github", label: held.login, account: held.id }} onClose={close} />
        ) : (
          <NewTokenDialog theme={theme} account={held} onClose={close} />
        )
      ) : null}
    </>
  );
}

// Opened by itself once in this tab: coming back to the page shows the button instead.
const opened = new Set<string>();

function Done({ theme, entry }: { theme: Theme; entry: Pending }) {
  const { id, serverID, projectId, noBranch, branch } = entry;
  const online = useHosts().find((h) => h.serverId === serverID)?.status === "online";
  // Only in front of the user, and not where something is to be read first.
  const opens = !noBranch && !opened.has(id);
  const [waiting, setWaiting] = useState(opens);
  useEffect(() => {
    if (!opens || !projectId) return;
    let looks = 0;
    const look = () => {
      const at = place();
      if (at?.screenId === "project" && at.id === id && compose(serverID, projectId)) opened.add(id);
      // Paseo in this browser may not know the project yet.
      else if (++looks < 10) return;
      clearInterval(timer);
      setWaiting(false);
    };
    const timer = setInterval(look, 500);
    return () => clearInterval(timer);
  }, []);
  return (
    <>
      <Status theme={theme} spinning={waiting}>
        {noBranch ? `There is no branch ${branch}. The project is on its default branch.` : "Your project is ready."}
      </Status>
      {waiting || !projectId ? null : (
        <Button testID="kaw-project-open" kind="primary" label="Open project" disabled={!online} onPress={() => compose(serverID, projectId)} />
      )}
    </>
  );
}
