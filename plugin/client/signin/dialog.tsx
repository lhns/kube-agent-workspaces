// Signing in as a dialog. It takes nothing from the rest of the plugin but the small controls.
import { openExternalUrl } from "@getpaseo/plugin/client";
import { copyText, Modal, TextInput } from "@getpaseo/plugin/client/ui";
import { useEffect, useRef, useState } from "react";
import { ActivityIndicator, Text, View } from "react-native";
import { Button, inputStyle, Note, useAction, type Theme } from "../controls";
import { asksAgain, lineCount, pastedCode, readSignIn, signInWarning, succeeded, type Account } from "./signin";
import { findSession, showTerminal, startSession, type Session } from "./terminal";

// What Paseo's web app has on top of the plugin SDK's types, which leave the DOM out.
declare const document: {
  visibilityState: string;
  addEventListener(type: "visibilitychange", listener: () => void): void;
  removeEventListener(type: "visibilitychange", listener: () => void): void;
};

export interface SignInProps {
  theme: Theme;
  serverId: string;
  // The folder the sign-in's terminal belongs to.
  directory: string;
  // What the user knows the place as.
  name: string;
  account: Account;
  // Whether the installation tracks model costs.
  costs: boolean;
  // Closed after signing in. `complete`: nothing is left to do, as when the repository was copied in.
  onDone(complete: boolean): void;
  onClose(): void;
  // A second way out of the first step, with why it is offered.
  alternative?: { note: string; label: string; onPress(): Promise<unknown> } | undefined;
}

// What the terminal last said; `lines` is undefined when it is gone.
interface Seen {
  lines: string[] | undefined;
  offline: boolean;
  now: number;
}

// Follows the terminal until the command has ended.
function useTerminal(session: Session | null, account: Account): Seen | null {
  const [seen, setSeen] = useState<Seen | null>(null);
  useEffect(() => {
    setSeen(null);
    if (!session) return;
    let stopped = false;
    let reading = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const read = async () => {
      if (stopped || reading) return;
      reading = true;
      clearTimeout(timer);
      let wait = 1000;
      try {
        const lines = await session.lines();
        if (stopped) return;
        setSeen({ lines, offline: false, now: Date.now() });
        const signIn = lines && readSignIn(lines, account);
        if (!signIn || signIn.end) stopped = true;
        // Signed in: nothing is left to see, and the code typed there goes with it.
        if (signIn?.end?.status === 0 && signIn.end.exit === 0) void session.kill();
        if (signIn?.link) wait = 2000;
      } catch {
        if (!stopped) setSeen((last) => ({ lines: last?.lines ?? [], offline: true, now: Date.now() }));
      } finally {
        reading = false;
        if (!stopped) timer = setTimeout(read, wait);
      }
    };
    const visible = () => document.visibilityState === "visible" && void read();
    document.addEventListener("visibilitychange", visible);
    void read();
    return () => {
      stopped = true;
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", visible);
    };
  }, [session, account]);
  return seen;
}

export function SignInDialog({ theme, serverId, directory, name, account, costs, onDone, onClose, alternative }: SignInProps) {
  const [looking, setLooking] = useState(true);
  const [running, setRunning] = useState<{ session: Session; since: number } | null>(null);
  const [typed, setTyped] = useState("");
  const [sent, setSent] = useState<{ at: number; lines: number } | null>(null);
  const [refused, setRefused] = useState(false);
  // GitHub asks first what a sign-in opens to the sandbox; Claude and Codex start at once.
  const asks = account.id === "github";
  const cancelled = useRef(false);
  const { busy, error, run } = useAction();
  const session = running?.session ?? null;
  const seen = useTerminal(session, account);

  // A sign-in this browser left running, or that ended meanwhile, is taken up again.
  useEffect(() => {
    void (async () => {
      try {
        const found = await findSession(serverId, account);
        // Cancelled while looking.
        if (found && cancelled.current) await found.kill();
        else if (found) setRunning({ session: found, since: Date.now() });
        else if (!asks && !cancelled.current) start();
      } catch {
        // Starting one says what is wrong.
        if (!asks && !cancelled.current) start();
      } finally {
        setLooking(false);
      }
    })();
  }, [serverId, account]);

  const start = () =>
    run(async () => {
      await session?.kill();
      setRunning(null);
      setSent(null);
      setRefused(false);
      setTyped("");
      const started = await startSession(serverId, directory, name, account);
      if (cancelled.current) await started.kill();
      else setRunning({ session: started, since: Date.now() });
    });

  const cancel = () => {
    cancelled.current = true;
    void session?.kill();
    onClose();
  };

  const lines = seen?.lines;
  const signIn = lines && readSignIn(lines, account);
  const end = signIn?.end;
  const signedIn = Boolean(signIn && succeeded(signIn, account));
  const done = () => {
    // The result has been seen; a failed copy can be tried again.
    void session?.kill();
    onDone(end?.exit === 0);
  };
  // Closing any other way than by Cancel leaves a sign-in running.
  const close = () => (signedIn ? done() : onClose());
  const age = running && seen ? seen.now - running.since : 0;
  const waited = sent && seen ? seen.now - sent.at : 0;
  const again = Boolean(sent && lines && asksAgain(lines, sent.lines));
  const checking = Boolean(sent && !again && waited < 20000);
  const gone = Boolean(seen && !seen.offline && !lines);
  const silent = !end && !gone && !signIn?.link && !signIn?.cloning && age > 30000;
  const host = signIn?.link ? new URL(signIn.link).hostname : "";

  const send = () =>
    run(async () => {
      const code = pastedCode(typed);
      setRefused(!code);
      if (!code || !session) return;
      // Typed into an unreachable sandbox the code would be lost, so first see that it answers.
      const before = await session.lines().catch(() => {
        throw new Error("The sandbox isn't reachable. The code wasn't sent.");
      });
      if (!before) return;
      await session.write(code);
      // Apart, as a command that looks for pastes may take an Enter that comes with the text as part of it.
      setTimeout(() => void session.write("\r").catch(() => {}), 150);
      setSent({ at: Date.now(), lines: lineCount(before) });
      setTyped("");
    });

  const say = (text: string, tone: "normal" | "muted" | "danger" = "normal") => (
    <Note theme={theme} tone={tone} testID="kaw-signin-status">
      {text}
    </Note>
  );
  const retry = (label: string) => <Button theme={theme} testID="kaw-signin-retry" label={label} disabled={busy} onPress={start} />;
  const terminal = session ? (
    <Button theme={theme} testID="kaw-signin-terminal" label="Show the terminal instead" onPress={() => showTerminal(serverId, session)} />
  ) : null;
  const open = signIn?.link ? (
    <View style={{ alignItems: "flex-start" }}>
      <Button theme={theme} testID="kaw-signin-open" kind="primary" label={`Open ${host}`} onPress={() => void openExternalUrl(signIn.link!)} />
    </View>
  ) : null;

  const spinner = (text: string) => (
    <View style={{ flexDirection: "row", alignItems: "center", gap: 12 }}>
      <ActivityIndicator color={theme.colors.foregroundMuted} />
      {say(text, "muted")}
    </View>
  );
  // Where the login goes, under the steps of a sign-in that started by itself.
  const stored = asks ? null : (
    <Note theme={theme} testID="kaw-signin-stored">
      {signInWarning(account, name, costs)}
    </Note>
  );

  let body;
  let actions;
  if (looking) {
    body = say("One moment…", "muted");
  } else if (!running && !asks) {
    body = busy || !error ? spinner("Getting the sign-in link…") : null;
    if (!busy && error) actions = retry("Try again");
  } else if (!running) {
    body = (
      <>
        {alternative ? (
          <Note theme={theme} tone="normal">
            {alternative.note}
          </Note>
        ) : null}
        <Note theme={theme} tone="normal">
          {signInWarning(account, name, costs)}
        </Note>
        {busy ? say("Getting the sign-in link…", "muted") : null}
      </>
    );
    actions = (
      <>
        {alternative ? (
          <Button
            theme={theme}
            testID="kaw-other"
            label={alternative.label}
            disabled={busy}
            onPress={() =>
              run(async () => {
                await alternative.onPress();
                onClose();
              })
            }
          />
        ) : null}
        <Button theme={theme} testID="kaw-confirm" kind="primary" label="Continue" disabled={busy} onPress={start} />
      </>
    );
  } else if (signedIn) {
    body = say(end!.exit === 0 ? `You are signed in to ${account.name} in ${name}.` : "You are signed in, but the repository couldn't be copied in.");
    actions = (
      <>
        {end!.exit === 0 ? null : terminal}
        <Button theme={theme} testID="kaw-signin-done" kind="primary" label="Done" onPress={done} />
      </>
    );
  } else if (end) {
    body = say(account.id === "claude" ? "That didn't work. The code may be wrong or expired." : "That didn't work. The code may have expired.", "danger");
    actions = (
      <>
        {terminal}
        {retry(account.id === "claude" ? "Try again" : "Get a new code")}
      </>
    );
  } else if (gone) {
    body = say("The sign-in was interrupted.", "danger");
    actions = retry("Try again");
  } else if (signIn?.cloning) {
    body = say("You are signed in. Copying the repository in…");
    actions = terminal;
  } else if (!signIn?.link) {
    body = silent ? say("The sign-in link didn't show up.", "muted") : spinner("Getting the sign-in link…");
    if (silent) {
      actions = (
        <>
          {terminal}
          {retry("Try again")}
        </>
      );
    }
  } else if (account.id === "claude") {
    body = (
      <>
        <Note theme={theme} tone="normal">
          Sign in on Claude's page. It then shows a code to copy.
        </Note>
        {open}
        {checking ? (
          say("Checking the code…", "muted")
        ) : (
          <>
            {again || refused ? say("That doesn't look like the whole code. Copy all of it, including the # in the middle.", "danger") : null}
            {sent && !again ? say("Nothing yet. Check that you copied the whole code.") : null}
            <Note theme={theme} tone="normal">
              Paste the code here.
            </Note>
            <TextInput
              testID="kaw-signin-code"
              accessibilityLabel="Paste the code here."
              autoFocus
              autoCapitalize="none"
              autoCorrect={false}
              value={typed}
              onChangeText={setTyped}
              onSubmitEditing={send}
              style={inputStyle(theme)}
            />
          </>
        )}
      </>
    );
    actions = (
      <>
        {waited > 60000 ? (
          <>
            {terminal}
            {retry("Try again")}
          </>
        ) : null}
        {checking ? null : (
          <Button theme={theme} testID="kaw-signin-send" kind="primary" label="Sign in" disabled={busy || typed.trim() === ""} onPress={send} />
        )}
      </>
    );
  } else {
    const github = account.id === "github";
    body = (
      <>
        {signIn.code ? (
          <>
            <Note theme={theme} tone="normal">
              {`Enter this code on ${github ? "GitHub's" : "OpenAI's"} page:`}
            </Note>
            <View style={{ flexDirection: "row", flexWrap: "wrap", alignItems: "center", gap: 12 }}>
              <Text testID="kaw-device-code" selectable style={{ color: theme.colors.foreground, fontSize: 28, fontWeight: "600", letterSpacing: 2 }}>
                {signIn.code}
              </Text>
              <Button theme={theme} testID="kaw-signin-copy" label="Copy code" onPress={() => void copyText(signIn.code!)} />
            </View>
          </>
        ) : (
          say("The code couldn't be read.", "danger")
        )}
        {open}
        {say(github ? "GitHub should name the app as GitHub CLI. Waiting for you to finish there." : "Waiting for you to finish there. The code works for 15 minutes.", "muted")}
        {github ? null : (
          <Note theme={theme}>If ChatGPT says device codes are turned off, turn them on in its security settings.</Note>
        )}
      </>
    );
    if (!signIn.code) actions = terminal;
  }

  return (
    <Modal title={`Sign in to ${account.label}`} open onOpenChange={(open) => !open && close()}>
      <Modal.Content>
        {/* What changes here is read out by screen readers. */}
        <View accessibilityLiveRegion="polite" style={{ gap: 16 }}>
          {body}
          {seen?.offline ? say("The sandbox isn't reachable.", "danger") : null}
          {error ? (
            <Note theme={theme} tone="danger" testID="kaw-dialog-error">
              {error}
            </Note>
          ) : null}
          {signedIn ? null : stored}
        </View>
        <View style={{ flexDirection: "row", justifyContent: "flex-end", flexWrap: "wrap", gap: 8 }}>
          {signedIn ? null : <Button theme={theme} testID="kaw-cancel" label="Cancel" onPress={cancel} />}
          {actions}
        </View>
      </Modal.Content>
    </Modal>
  );
}
