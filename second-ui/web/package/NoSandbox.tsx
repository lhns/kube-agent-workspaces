// Ours: the home screen while no sandbox is connected, in place of the one about pairing a computer.
import { SidebarInset } from "../components/ui/sidebar";
import { SidebarTrigger } from "../components/ui/sidebar";
import { Outdated, useOutdated } from "./restart";
import { SandboxesButton } from "./Sandboxes";

export function HostedEmptyState() {
  const outdated = useOutdated().length > 0;
  return (
    <SidebarInset className="h-dvh min-h-0 overflow-hidden">
      <div className="p-2 md:hidden">
        <SidebarTrigger />
      </div>
      <div className="flex flex-1 flex-col items-center justify-center gap-3 overflow-y-auto p-6 text-center">
        <h1 className="font-medium text-lg">No sandbox is connected</h1>
        {outdated ? <Outdated /> : <p className="text-muted-foreground text-sm">Start one to chat with an agent in it.</p>}
        <SandboxesButton {...(outdated ? { variant: "outline" as const } : {})} />
      </div>
    </SidebarInset>
  );
}
