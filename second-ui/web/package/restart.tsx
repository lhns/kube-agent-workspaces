// Ours: restarting a sandbox, and the ones that must be restarted to be used here.
import { useState, useSyncExternalStore } from "react";

import { Button } from "../components/ui/button";
import { stackedThreadToast, toastManager } from "../components/ui/toast";
import { answering, api } from "./api";
import { restarter } from "./rules/client/account/model";
import type { Workspace } from "./rules/client/api";
import { Ask, problem, Text, useLoad } from "./ui";

export const restart = restarter(api, (ms) => new Promise((resolve) => setTimeout(resolve, ms)));

export const OUTDATED = "This sandbox is from before this interface. Restart it once to use it here.";

// The platform says so; nothing is guessed from how long a sandbox is silent.
export const isOutdated = (box: Workspace) => box.secondUI === "restart";

// What the module knows changes without the page hearing of it, and upstream's compiler draws only
// what it sees change: these say it.
const everySecond = (changed: () => void) => {
  const timer = setInterval(changed, 1000);
  return () => clearInterval(timer);
};
export const useAnswering = (serverID: string) => useSyncExternalStore(everySecond, () => answering.has(serverID));

export const useRestarting = (name: string) => useSyncExternalStore(restart.subscribe, () => restart.state(name));

export function RestartButton({ name }: { name: string }) {
  const state = useRestarting(name);
  const [asked, setAsked] = useState(false);
  return (
    <>
      <Button size="sm" disabled={Boolean(state)} onClick={() => setAsked(true)}>
        {state ? "Restarting…" : "Restart"}
      </Button>
      {asked ? (
        <Ask
          title={`Restart ${name}?`}
          action="Restart"
          onClose={() => setAsked(false)}
          onSubmit={async () => {
            // Goes on by itself: the button says how far it is.
            void restart.run(name).catch((error: unknown) =>
              toastManager.add(
                stackedThreadToast({ type: "error", title: `${name} couldn't be restarted`, // Its own sentence (account/model.ts).
                description: error instanceof Error ? error.message : problem(error) }),
              ),
            );
          }}
        >
          <Text tone="normal">A running answer ends, as does whatever else agents are doing in it. Your files stay.</Text>
        </Ask>
      ) : null}
    </>
  );
}

export function OutdatedRow({ box }: { box: Workspace }) {
  return (
    <li className="flex flex-wrap items-center justify-between gap-2 rounded-xl border p-3 text-start" data-outdated={box.name}>
      <div className="min-w-0 flex-1 basis-52">
        <div className="wrap-anywhere font-medium text-sm">{box.name}</div>
        <Text>{OUTDATED}</Text>
      </div>
      <RestartButton name={box.name} />
    </li>
  );
}

// The sandboxes to restart, also while they do.
export function useOutdated(): Workspace[] {
  const boxes = useLoad(api.workspaces, () => 3000).data ?? [];
  return boxes.filter((box) => isOutdated(box) || restart.state(box.name));
}

export function Outdated() {
  const boxes = useOutdated();
  if (!boxes.length) return null;
  return (
    <ul className="mt-4 flex w-full max-w-xl flex-col gap-2 px-2">
      {boxes.map((box) => (
        <OutdatedRow key={box.name} box={box} />
      ))}
    </ul>
  );
}
