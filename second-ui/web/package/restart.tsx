// Ours: restarting a sandbox, and the ones that must be restarted to be used here: those that run
// and don't answer as an environment, being from before this interface was switched on.
import { useState, useSyncExternalStore } from "react";

import { Button } from "../components/ui/button";
import { stackedThreadToast, toastManager } from "../components/ui/toast";
import { answering, api, unanswered } from "./api";
import { restarter } from "./rules/client/account/model";
import type { Workspace } from "./rules/client/api";
import { Ask, problem, Text, useLoad } from "./ui";

export const restart = restarter(api, (ms) => new Promise((resolve) => setTimeout(resolve, ms)));

export const OUTDATED = "This sandbox is from before this interface. Restart it once to use it here.";
// As the gateway says it (internal/gateway/secondui.go): no restart helps there.
const NO_INTERFACE = "its profile has no image for this interface";
// The user API doesn't say why a sandbox doesn't answer; one that is only starting does by then.
const PATIENCE = 20000;
// One made a moment ago isn't from before, however long its first start takes.
const NEW = 5 * 60000;

export function isOutdated({ phase, powerState, serverID, message, createdAt }: Workspace) {
  const since = unanswered.get(serverID);
  if (phase !== "Running" || powerState !== "On" || answering.has(serverID) || message === NO_INTERFACE) return false;
  return since !== undefined && Date.now() - since > PATIENCE && !(Date.now() - Date.parse(createdAt) < NEW);
}

// What the module knows changes without the page hearing of it, and upstream's compiler draws only
// what it sees change: these say it.
const everySecond = (changed: () => void) => {
  const timer = setInterval(changed, 1000);
  return () => clearInterval(timer);
};
export const useAnswering = (serverID: string) => useSyncExternalStore(everySecond, () => answering.has(serverID));
export const useIsOutdated = (box: Workspace) => useSyncExternalStore(everySecond, () => isOutdated(box));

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
