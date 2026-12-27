// Signing in to an account: the sign-in service runs the vendor's command (ADR 0032), and this
// shows its link and takes the code, or for GitHub (ADR 0035) shows the code to type there.
// Closing the dialog ends it; a dropped page doesn't.
import { openExternalUrl } from "@getpaseo/plugin/client";
import { copyText, Modal, TextInput } from "@getpaseo/plugin/client/ui";
import { useQuery } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { ActivityIndicator, Text, View } from "react-native";
import { ApiError, type SignInState, type Workspace } from "../api";
import { Button, inputStyle, message, Note, useAction, type Theme } from "../controls";
import { api } from "../data";
import { accountName } from "../model";
import { store } from "../open";
import { accounts as signIns, allowedLink, pastedCode } from "../signin/signin";
import { Added } from "./added";
import { useRefreshAccounts } from "./data";
import { keepSignIn, signInFor, type PendingSignIn } from "./model";

const [claude] = signIns;
// The only place a GitHub sign-in sends the user.
const deviceLink = "https://github.com/login/device";

export function AccountSignIn({
  theme,
  pending,
  sandbox,
  onSignedIn,
  onClose,
}: {
  theme: Theme;
  pending: PendingSignIn;
  // The sandbox whose chat asked for it.
  sandbox?: Workspace | undefined;
  onSignedIn?(): void;
  onClose(): void;
}) {
  const refresh = useRefreshAccounts();
  const [state, setState] = useState<SignInState | null>(null);
  // What went wrong with the last request, and whether the sign-in is gone with it.
  const [problem, setProblem] = useState<{ text: string; over: boolean } | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [typed, setTyped] = useState("");
  const [odd, setOdd] = useState(false);
  const { busy, error, run } = useAction();
  const kept = useRef(pending);
  const cancelled = useRef(false);
  // A look that started before a code was sent says nothing about it.
  const sent = useRef(0);

  useEffect(() => {
    let stopped = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const look = async () => {
      const before = sent.current;
      let wait = 1000;
      try {
        let found: SignInState;
        const { id } = kept.current;
        if (id) found = await api.signInState(id);
        else {
          found = await api.startSignIn(signInFor(kept.current));
          if (cancelled.current) return void api.cancelSignIn(found.id).catch(() => {});
          kept.current = { ...kept.current, id: found.id };
          keepSignIn(store(), kept.current);
        }
        if (stopped) return;
        if (before === sent.current) setState(found);
        setProblem(null);
        if (found.state === "done") {
          onSignedIn?.();
          return void refresh();
        }
        if (found.state === "failed") return;
        if (found.state === "waiting") wait = 3000;
      } catch (e) {
        if (stopped) return;
        // Without an id nothing runs; an unknown one ended with the service.
        const over = !kept.current.id || (e instanceof ApiError && e.code === "not_found");
        setProblem({ text: over && kept.current.id ? "The sign-in was interrupted." : message(e), over });
        if (over) return;
        wait = 3000;
      }
      timer = setTimeout(look, wait);
    };
    keepSignIn(store(), kept.current);
    void look();
    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  }, [attempt]);

  const again = () => {
    kept.current = { ...kept.current };
    delete kept.current.id;
    setState(null);
    setProblem(null);
    setTyped("");
    setOdd(false);
    setAttempt((n) => n + 1);
  };
  const running = !problem?.over && state?.state !== "done" && state?.state !== "failed";
  const close = () => {
    cancelled.current = true;
    keepSignIn(store(), undefined);
    // A token that is there already is stored first.
    if (running && kept.current.id) void api.cancelSignIn(kept.current.id).then(refresh, () => {});
    onClose();
  };
  const send = () =>
    run(async () => {
      const code = pastedCode(typed);
      setOdd(!code);
      if (!code || !kept.current.id) return;
      sent.current++;
      setState(await api.signInCode(kept.current.id, code));
      setTyped("");
    });

  const github = pending.provider === "github";
  // The login is only known once the account is there.
  const added = useQuery({ queryKey: ["accounts"], queryFn: api.accounts, enabled: github && state?.state === "done", refetchOnMount: "always" }).data;
  const account = added?.git?.accounts.find((a) => a.id === state?.account);

  if (state?.state === "done" && !pending.account && !github) {
    return <Added theme={theme} label={pending.label} sandbox={sandbox} onClose={close} />;
  }

  const say = (text: string, tone: "normal" | "muted" | "danger" = "normal") => (
    <Note theme={theme} tone={tone} testID="kaw-signin-status">
      {text}
    </Note>
  );
  const wait = (text: string) => (
    <View style={{ flexDirection: "row", alignItems: "center", gap: 12 }}>
      <ActivityIndicator color={theme.colors.foregroundMuted} />
      {say(text, "muted")}
    </View>
  );
  const link = state?.link ? (github ? (state.link === deviceLink ? deviceLink : undefined) : allowedLink(state.link, claude)) : undefined;

  let body;
  let action;
  if (state?.state === "done") {
    if (!github) body = say(`${pending.label} is signed in. Running sandboxes use it at once.`);
    else if (pending.account) body = say("Your sandboxes use it within two minutes.");
    else body = say(account ? `Added ${accountName(account)}. Choose it for a sandbox under Access, or in New project.` : "The account was added.");
  } else if (problem?.over || state?.state === "failed" || (state?.state === "waiting" && !link)) {
    body = say(problem?.text || state?.message || "Signing in didn't work. Try again.", "danger");
    action = <Button wide testID="kaw-signin-retry" kind="primary" label="Try again" onPress={again} />;
  } else if (state?.state === "waiting" && link && github) {
    body = (
      <>
        <Note theme={theme} tone="normal">
          Enter this code on GitHub's page:
        </Note>
        <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 12 }}>
          <Text testID="kaw-device-code" selectable style={{ color: theme.colors.foreground, fontSize: 28, fontWeight: "600", letterSpacing: 2 }}>
            {state.userCode}
          </Text>
          <Button testID="kaw-signin-copy" label="Copy code" onPress={() => void copyText(state.userCode ?? "")} />
        </View>
        <View style={{ alignItems: "flex-start" }}>
          <Button testID="kaw-signin-open" kind="primary" label="Open github.com" onPress={() => void openExternalUrl(link)} />
        </View>
        {wait('GitHub names the app "GitHub CLI". Waiting for you to finish there.')}
      </>
    );
  } else if (state?.state === "waiting" && link) {
    body = (
      <>
        <Note theme={theme} tone="normal">
          Sign in on Claude's page. It then shows a code to copy.
        </Note>
        <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
          <Button testID="kaw-signin-open" kind="primary" label={`Open ${new URL(link).hostname}`} onPress={() => void openExternalUrl(link)} />
          <Button testID="kaw-signin-copy" label="Copy link" onPress={() => void copyText(link)} />
        </View>
        {state.codeRefused || odd ? say("That code didn't work. Open the page again and copy the new code.", "danger") : null}
        <Note theme={theme} tone="normal">
          Paste the code from the page.
        </Note>
        <TextInput
          testID="kaw-signin-code"
          accessibilityLabel="Paste the code from the page."
          autoCapitalize="none"
          autoCorrect={false}
          value={typed}
          onChangeText={setTyped}
          onSubmitEditing={send}
          style={inputStyle(theme)}
        />
      </>
    );
    action = <Button wide testID="kaw-signin-send" kind="primary" label="Continue" disabled={busy || typed.trim() === ""} onPress={send} />;
  } else {
    body = wait(state?.state !== "checking" ? "Getting the sign-in link…" : github ? "Saving the account…" : "Checking the code…");
  }

  return (
    <Modal title={github ? "Sign in to GitHub" : pending.account ? `Sign in to ${pending.label}` : "Sign in with Claude"} open onOpenChange={(open) => !open && close()}>
      <Modal.Content>
        {/* What changes here is read out by screen readers. */}
        <View accessibilityLiveRegion="polite" style={{ gap: 16 }}>
          {body}
          {problem && !problem.over ? say(problem.text, "danger") : null}
          {error ? (
            <Note theme={theme} tone="danger" testID="kaw-dialog-error">
              {error}
            </Note>
          ) : null}
        </View>
        <View style={{ flexDirection: "row", flexWrap: "wrap", gap: 8 }}>
          {state?.state === "done" ? (
            <Button wide testID="kaw-added-done" kind="primary" label="Done" onPress={close} />
          ) : (
            <>
              <Button wide testID="kaw-cancel" label="Cancel" onPress={close} />
              {action}
            </>
          )}
        </View>
      </Modal.Content>
    </Modal>
  );
}
