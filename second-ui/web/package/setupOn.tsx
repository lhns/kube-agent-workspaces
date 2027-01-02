// Ours: "My setup" apart from its page (Setup.tsx): the switch and the messages on a sandbox's
// card, and what both read. What they say is plugin/client/setup/model.ts, as in Paseo's plugin.
import { useEffect, useRef, useState } from "react";

import { Button } from "../components/ui/button";
import { Switch } from "../components/ui/switch";
import { api } from "./api";
import { restart } from "./restart";
import type { SandboxSetup, Setup, Workspace } from "./rules/client/api";
import {
  arrival,
  asks,
  cardNotes,
  keptNote,
  saysTakenOut,
  shown,
  switchHint,
  switchLabel,
  takenOut,
  type Act,
  type Arrival,
  type Note,
} from "./rules/client/setup/model";
import { Ask, Modal, Text, useAction, useLoad } from "./ui";

// Whether the server has a setup at all: a gateway from before has neither page nor switch.
let offered: boolean | undefined;

export function useSetupOffered(): boolean {
  const [known, setKnown] = useState(offered);
  useEffect(() => {
    if (offered !== undefined) return;
    void api.setup().then(
      () => setKnown((offered = true)),
      // Anything else that goes wrong, the page says itself.
      (error: { code?: string }) => setKnown((offered = error?.code !== "not_found")),
    );
  }, []);
  return known === true;
}

const empty = (): SandboxSetup => ({ answered: false, version: "", full: false, kept: [] });

// What each sandbox that can tell says, asked again as `every` says. A failed request counts as
// no answer. `round` asks again at once.
export function useAsked(
  workspaces: readonly Workspace[],
  every: (said: ReadonlyMap<string, SandboxSetup>) => number | false,
  round = 0,
): ReadonlyMap<string, SandboxSetup> {
  const [said, setSaid] = useState<ReadonlyMap<string, SandboxSetup>>(new Map());
  const asked = workspaces.filter(asks).map((w) => w.name);
  const key = asked.join("\n");
  const latest = useRef(every);
  latest.current = every;
  useEffect(() => {
    if (!key) return;
    let gone = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const read = async () => {
      const got = new Map(
        await Promise.all(key.split("\n").map(async (name) => [name, await api.sandboxSetup(name).catch(empty)] as const)),
      );
      if (gone) return;
      setSaid(got);
      const wait = latest.current(got);
      if (wait) timer = setTimeout(read, wait);
    };
    void read();
    return () => {
      gone = true;
      clearTimeout(timer);
    };
  }, [key, round]);
  return said;
}

// One that is just saved: watched until every running sandbox has it, or for a while.
export interface Sent {
  done: "Saved" | "Deleted";
  version: string;
  path?: string;
  at: number;
}

// `current`: the setup's version now. Once it has moved on from what was saved, nothing more is
// said of that save: no sandbox will report the old version.
export function useArrival(sent: Sent | null, workspaces: readonly Workspace[], round: number, current: string): Arrival | null {
  const reached = useRef<Sent | null>(null);
  if (sent && current === sent.version) reached.current = sent;
  const [now, setNow] = useState(Date.now);
  const settled = useRef<Sent | null>(null);
  const said = useAsked(sent ? workspaces : [], () => (settled.current === sent ? false : 1000), round + (sent?.at ?? 0));
  const found = sent ? arrival(sent.done, workspaces, said, sent, now - sent.at) : null;
  const waiting = found?.waiting;
  useEffect(() => {
    if (waiting === false) settled.current = sent;
    if (!waiting) return;
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [waiting, sent]);
  return sent && reached.current === sent && current !== sent.version ? null : found;
}

// A sentence, its paths in monospace. Text only, whatever a sandbox called a file.
export function Sentence({ note }: { note: Note }) {
  return (
    <div className="min-w-0 flex-1 basis-52" data-testid="kaw-setup-note">
      <p className="wrap-anywhere text-foreground text-sm">
        {note.parts.map((part, i) =>
          typeof part === "string" ? (
            part
          ) : (
            <span key={i} className="font-mono">
              {shown(part.path)}
            </span>
          ),
        )}
      </p>
      {note.sub ? <Text>{note.sub}</Text> : null}
    </div>
  );
}

// The sentences with their buttons. "Use mine" and "Remove" send what the sentence was made of,
// and a refusal shows what is there now before anything is asked again.
export function Notes({ sandbox, notes, onAct, onChange }: {
  sandbox: string;
  notes: Note[];
  onAct?(act: Act): void;
  // Something was done in the sandbox: read again.
  onChange(): void;
}) {
  const { busy, error, run } = useAction();
  if (!notes.length && !error) return null;
  const act = (what: Act) => {
    if (what.kind !== "use" && what.kind !== "remove") return onAct?.(what);
    void run(async () => {
      try {
        await api.replaceInSandbox(sandbox, what.path, what.seen);
      } finally {
        onChange();
      }
    });
  };
  return (
    <div className="space-y-2">
      {notes.map((note) => (
        <div key={note.key} className="flex flex-wrap items-center justify-between gap-2" data-note={note.key}>
          <Sentence note={note} />
          {note.button ? (
            <Button size="sm" variant="outline" type="button" disabled={busy} onClick={() => act(note.button!.act)}>
              {note.button.label}
            </Button>
          ) : null}
        </div>
      ))}
      {error ? <Text tone="danger" data-testid="kaw-setup-refused">{error}</Text> : null}
    </div>
  );
}

export function SwitchRow({ hint, checked, disabled = false, onChange }: { hint: string; checked: boolean; disabled?: boolean; onChange(on: boolean): void }) {
  return (
    <div className="flex items-center justify-between gap-3">
      <div className="min-w-0">
        <div className="text-sm">{switchLabel}</div>
        <Text>{hint}</Text>
      </div>
      <Switch checked={checked} disabled={disabled} aria-label={switchLabel} onCheckedChange={(on) => onChange(on === true)} />
    </div>
  );
}

// "Use my setup" of a sandbox to be made. Not shown with a gateway from before it.
export function UseSetup({ value, onChange }: { value: boolean; onChange(on: boolean): void }) {
  return useSetupOffered() ? <SwitchRow hint={switchHint} checked={value} onChange={onChange} /> : null;
}

// The sandboxes this tab switched the setup off in, which say that once.
const OFF = "kaw-setup-off";
const switchedOff = (): string[] => {
  try {
    return JSON.parse(sessionStorage.getItem(OFF) ?? "[]") as string[];
  } catch {
    return [];
  }
};

// The setup, for all cards of a page.
export function useCardSetup(): Setup | undefined {
  // A server without a setup isn't asked again.
  return useLoad(api.setup, () => offered !== false && 15000).data;
}

export function SetupOnCard({ workspace, setup, onDone, onScript, onDisk }: {
  workspace: Workspace;
  setup: Setup;
  onDone(): void;
  onScript(): void;
  onDisk(): void;
}) {
  const { name, useSetup } = workspace;
  const { busy, error, run } = useAction();
  const [asked, setAsked] = useState<"list" | "restart" | null>(null);
  const [round, setRound] = useState(0);
  const said = useAsked([workspace], (got) => (got.get(name)?.script?.state === "running" ? 3000 : 10000), round).get(name);
  const again = () => setRound((n) => n + 1);
  const notes = cardNotes(workspace, said, setup.files.length > 0 || setup.script !== undefined);
  const out = saysTakenOut(workspace, switchedOff().includes(name), setup.script !== undefined);
  const act = (what: Act) => {
    if (what.kind === "script") return onScript();
    if (what.kind === "disk") return onDisk();
    if (what.kind === "list" || what.kind === "restart") return setAsked(what.kind);
    if (what.kind === "run")
      void run(async () => {
        try {
          await api.runSetup(name, setup.version);
        } finally {
          again();
        }
      });
  };
  return (
    <div className="space-y-2 border-t pt-3" data-testid="kaw-setup">
      <SwitchRow
        hint={out ? takenOut : switchHint}
        checked={useSetup === true}
        disabled={busy}
        onChange={(on) =>
          void run(async () => {
            await api.patch(name, { useSetup: on });
            const others = switchedOff().filter((n) => n !== name);
            sessionStorage.setItem(OFF, JSON.stringify(on ? others : [...others, name]));
            again();
          }).then(onDone)
        }
      />
      <Notes sandbox={name} notes={notes} onAct={act} onChange={again} />
      {error ? <Text tone="danger">{error}</Text> : null}
      {asked === "list" && said ? (
        <Modal
          title={`Files that stay as they are in ${name}`}
          onClose={() => setAsked(null)}
          footer={
            <Button type="button" variant="outline" onClick={() => setAsked(null)}>
              Close
            </Button>
          }
        >
          <Notes sandbox={name} notes={said.kept.map((k) => keptNote(name, k, useSetup === true))} onChange={again} />
        </Modal>
      ) : null}
      {asked === "restart" ? <RestartAsk name={name} onClose={() => setAsked(null)} /> : null}
    </div>
  );
}

export function RestartAsk({ name, onClose }: { name: string; onClose(): void }) {
  return (
    <Ask
      title={`Restart ${name}?`}
      action="Restart"
      onClose={onClose}
      onSubmit={async () => {
        // Goes on by itself; the sandbox's card says how far it is.
        void restart.run(name).catch(() => {});
      }}
    >
      <Text tone="normal">A running answer ends, as does whatever else agents are doing in it. Your files stay.</Text>
    </Ask>
  );
}
