// Ours: signing in to an account, as Paseo's plugin does (plugin/client/account/sign-in.tsx): the
// sign-in service runs the vendor's command, and this shows its link and takes the code, or for
// GitHub shows the code to type there. Closing the dialog ends it; a dropped page doesn't.
import { useEffect, useRef, useState, type ReactNode } from "react";

import { Button } from "../components/ui/button";
import { api } from "./api";
import { keepSignIn, signInFor, type PendingSignIn } from "./rules/client/account/model";
import { ApiError, type SignInState } from "./rules/client/api";
import { accountName } from "./rules/client/model";
import { accounts as signIns, allowedLink, pastedCode } from "./rules/client/signin/signin";
import { Field, Modal, problem as say, Text, useAction } from "./ui";

const [claude] = signIns;
// The only place a GitHub sign-in sends the user.
const deviceLink = "https://github.com/login/device";

const open = (link: string) => void window.open(link, "_blank", "noopener,noreferrer");
// Only a secure page may copy; this one is.
const copy = (text: string) => void navigator.clipboard.writeText(text).catch(() => {});

export function SignIn({ pending, onSignedIn, onClose }: { pending: PendingSignIn; onSignedIn(): void; onClose(): void }) {
  const [state, setState] = useState<SignInState | null>(null);
  // What went wrong with the last request, and whether the sign-in is gone with it.
  const [problem, setProblem] = useState<{ text: string; over: boolean } | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [typed, setTyped] = useState("");
  const [odd, setOdd] = useState(false);
  const [login, setLogin] = useState("");
  const { busy, error, run } = useAction();
  const kept = useRef(pending);
  const cancelled = useRef(false);
  // A look that started before a code was sent says nothing about it.
  const sent = useRef(0);
  const github = pending.provider === "github";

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
          keepSignIn(localStorage, kept.current);
        }
        if (stopped) return;
        if (before === sent.current) setState(found);
        setProblem(null);
        if (found.state === "done") {
          onSignedIn();
          // The login is only known once the account is there.
          if (github) {
            const list = await api.accounts().catch(() => undefined);
            const account = list?.git?.accounts.find((a) => a.id === found.account);
            if (account) setLogin(accountName(account));
          }
          return;
        }
        if (found.state === "failed") return;
        if (found.state === "waiting") wait = 3000;
      } catch (e) {
        if (stopped) return;
        // Without an id nothing runs; an unknown one ended with the service.
        const over = !kept.current.id || (e instanceof ApiError && e.code === "not_found");
        setProblem({ text: over && kept.current.id ? "The sign-in was interrupted." : say(e), over });
        if (over) return;
        wait = 3000;
      }
      timer = setTimeout(look, wait);
    };
    keepSignIn(localStorage, kept.current);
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
    keepSignIn(localStorage, undefined);
    // A token that is there already is stored first.
    if (running && kept.current.id) void api.cancelSignIn(kept.current.id).then(onSignedIn, () => {});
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

  const link = state?.link ? (github ? (state.link === deviceLink ? deviceLink : undefined) : allowedLink(state.link, claude)) : undefined;
  const status = (text: string, tone: "normal" | "muted" | "danger" = "normal") => (
    <Text tone={tone} data-testid="kaw-signin-status">
      {text}
    </Text>
  );

  let body: ReactNode;
  let action: ReactNode;
  if (state?.state === "done") {
    if (!github) body = status(`${pending.label} is signed in. Running sandboxes use it at once.`);
    else if (pending.account) body = status("Your sandboxes use it within two minutes.");
    else body = status(login ? `Added ${login}. Choose it for a sandbox under Access.` : "The account was added.");
  } else if (problem?.over || state?.state === "failed" || (state?.state === "waiting" && !link)) {
    body = status(problem?.text || state?.message || "Signing in didn't work. Try again.", "danger");
    action = (
      <Button type="button" onClick={again}>
        Try again
      </Button>
    );
  } else if (state?.state === "waiting" && link && github) {
    body = (
      <>
        <Text tone="normal">Enter this code on GitHub's page:</Text>
        <div className="flex flex-wrap items-center gap-3">
          <span className="select-all font-semibold text-2xl tracking-widest" data-testid="kaw-device-code">
            {state.userCode}
          </span>
          <Button type="button" size="sm" variant="outline" onClick={() => copy(state.userCode ?? "")}>
            Copy code
          </Button>
        </div>
        <Button type="button" onClick={() => open(link)}>
          Open github.com
        </Button>
        {status('GitHub names the app "GitHub CLI". Waiting for you to finish there.', "muted")}
      </>
    );
  } else if (state?.state === "waiting" && link) {
    body = (
      <>
        <Text tone="normal">Sign in on Claude's page. It then shows a code to copy.</Text>
        <div className="flex flex-wrap gap-2">
          <Button type="button" onClick={() => open(link)}>
            {`Open ${new URL(link).hostname}`}
          </Button>
          <Button type="button" variant="outline" onClick={() => copy(link)}>
            Copy link
          </Button>
        </div>
        {state.codeRefused || odd ? status("That code didn't work. Open the page again and copy the new code.", "danger") : null}
        <Field label="Paste the code from the page." value={typed} onChange={(e) => setTyped(e.target.value)} />
      </>
    );
    action = (
      <Button type="submit" disabled={busy || typed.trim() === ""}>
        Continue
      </Button>
    );
  } else {
    body = status(state?.state !== "checking" ? "Getting the sign-in link…" : github ? "Saving the account…" : "Checking the code…", "muted");
  }

  return (
    <Modal
      title={github ? "Sign in to GitHub" : pending.account ? `Sign in to ${pending.label}` : "Sign in with Claude"}
      onClose={close}
      onSubmit={() => void send()}
      footer={
        state?.state === "done" ? (
          <Button type="button" onClick={close}>
            Done
          </Button>
        ) : (
          <>
            <Button type="button" variant="outline" onClick={close}>
              Cancel
            </Button>
            {action}
          </>
        )
      }
    >
      {/* What changes here is read out by screen readers. */}
      <div aria-live="polite" className="space-y-4">
        {body}
        {problem && !problem.over ? status(problem.text, "danger") : null}
        {error ? <Text tone="danger">{error}</Text> : null}
      </div>
    </Modal>
  );
}
