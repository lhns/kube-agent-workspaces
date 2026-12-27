// Ours: the list of the sandboxes with their state, and Start and Stop.
import { BoxIcon } from "lucide-react";
import { useEffect, useState, type ReactElement } from "react";

import { Badge } from "../components/ui/badge";
import { Button } from "../components/ui/button";
import {
  Dialog,
  DialogDescription,
  DialogHeader,
  DialogPanel,
  DialogPopup,
  DialogTitle,
  DialogTrigger,
} from "../components/ui/dialog";
import { SidebarMenuButton, SidebarMenuItem } from "../components/ui/sidebar";
import { answering, api } from "./api";
import type { Workspace as Sandbox } from "./rules/client/api";

const reason = (box: Sandbox) => {
  if (box.message && !answering.has(box.serverID)) return box.message;
  if (box.phase === "Running" && !answering.has(box.serverID)) {
    return "Waiting for the interface in the sandbox. If that takes over a minute, stop and start it.";
  }
  return "";
};

function SandboxList() {
  const [boxes, setBoxes] = useState<ReadonlyArray<Sandbox>>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState("");
  const [round, setRound] = useState(0);

  useEffect(() => {
    let gone = false;
    const read = () =>
      api.workspaces().then(
        (got) => gone || (setBoxes(got), setError("")),
        (e: Error) => gone || setError(e.message),
      );
    void read();
    const timer = setInterval(read, 3000);
    return () => {
      gone = true;
      clearInterval(timer);
    };
  }, [round]);

  const power = async (box: Sandbox, to: Sandbox["powerState"]) => {
    setBusy(box.name);
    try {
      await api.patch(box.name, { powerState: to });
      setRound((n) => n + 1);
    } catch (e) {
      setError((e as Error).message);
    }
    setBusy("");
  };

  return (
    <DialogPanel>
      {error ? <p className="mb-2 text-destructive text-sm">{error}</p> : null}
      {boxes?.length === 0 ? (
        <p className="text-muted-foreground text-sm">
          You have no sandbox yet. Make one in the platform's other interface.
        </p>
      ) : null}
      <ul className="flex flex-col gap-3">
        {boxes?.map((box) => (
          <li key={box.name} className="flex items-center gap-3" data-sandbox={box.name}>
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-2">
                <span className="truncate font-medium text-sm">{box.name}</span>
                <Badge variant={box.phase === "Error" ? "error" : "secondary"} size="sm">
                  {box.waitsForRoom ? "Waiting for room" : box.phase === "Off" ? "Stopped" : box.phase}
                </Badge>
              </div>
              <p className="text-muted-foreground text-xs">{reason(box)}</p>
            </div>
            <Button
              size="sm"
              variant="outline"
              disabled={busy === box.name}
              onClick={() => power(box, box.powerState === "On" ? "Off" : "On")}
            >
              {box.powerState === "On" ? "Stop" : "Start"}
            </Button>
          </li>
        ))}
      </ul>
    </DialogPanel>
  );
}

function SandboxDialog({ trigger }: { trigger: ReactElement<Record<string, unknown>> }) {
  return (
    <Dialog>
      <DialogTrigger render={trigger} />
      <DialogPopup className="max-w-md">
        <DialogHeader>
          <DialogTitle>Sandboxes</DialogTitle>
          <DialogDescription>Your agents run in these.</DialogDescription>
        </DialogHeader>
        <SandboxList />
      </DialogPopup>
    </Dialog>
  );
}

export const SandboxesItem = () => (
  <SidebarMenuItem className="min-w-0 *:max-w-full">
    <SandboxDialog
      trigger={
        <SidebarMenuButton aria-label="Sandboxes" title="Sandboxes" size="icon">
          <BoxIcon />
        </SidebarMenuButton>
      }
    />
  </SidebarMenuItem>
);

export const SandboxesButton = () => (
  <SandboxDialog trigger={<Button size="sm">Show sandboxes</Button>} />
);
