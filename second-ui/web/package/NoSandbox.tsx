// Ours: the home screen while no sandbox is connected, in place of the one about pairing a computer.
import { SidebarInset } from "../components/ui/sidebar";
import { SidebarTrigger } from "../components/ui/sidebar";
import { SandboxesButton } from "./Sandboxes";

export function HostedEmptyState() {
  return (
    <SidebarInset className="h-dvh min-h-0 overflow-hidden">
      <div className="p-2 md:hidden">
        <SidebarTrigger />
      </div>
      <div className="flex flex-1 flex-col items-center justify-center gap-3 p-6 text-center">
        <h1 className="font-medium text-lg">No sandbox is connected</h1>
        <p className="text-muted-foreground text-sm">Start one to chat with an agent in it.</p>
        <SandboxesButton />
      </div>
    </SidebarInset>
  );
}
