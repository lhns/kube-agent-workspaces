import type { PluginClientContext, PluginSidebarItemProps } from "@getpaseo/plugin/client";
import { SidebarRow } from "@getpaseo/plugin/client/ui";
import { SignInItem } from "./client/composer";
import { WorkspacesScreen } from "./client/screen";

function WorkspacesItem({ currentScreen, openScreen }: PluginSidebarItemProps) {
  return (
    <SidebarRow icon="Boxes" active={currentScreen?.screenId === "workspaces"} onPress={() => openScreen({ screenId: "workspaces" })} />
  );
}

export default function contribute(client: PluginClientContext) {
  client.addScreen({ id: "workspaces", title: "Sandboxes", Component: WorkspacesScreen });
  client.addSidebarHeaderItem({ id: "workspaces", title: "Sandboxes", Component: WorkspacesItem });
  client.addComposerItem({ id: "sign-in", Component: SignInItem });
  return () => {};
}
