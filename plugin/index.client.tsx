import type { PluginClientContext, PluginSidebarItemProps } from "@getpaseo/plugin/client";
import { SidebarRow } from "@getpaseo/plugin/client/ui";
import { WorkspacesScreen } from "./client/screen";

function WorkspacesItem({ currentScreen, openScreen }: PluginSidebarItemProps) {
  return (
    <SidebarRow icon="Boxes" active={currentScreen?.screenId === "workspaces"} onPress={() => openScreen({ screenId: "workspaces" })} />
  );
}

export default function contribute(client: PluginClientContext) {
  client.addScreen({ id: "workspaces", title: "Workspaces", Component: WorkspacesScreen });
  client.addSidebarHeaderItem({ id: "workspaces", title: "Workspaces", Component: WorkspacesItem });
  return () => {};
}
