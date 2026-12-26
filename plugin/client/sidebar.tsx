// Ours in Paseo's sidebar: a new project, the projects being set up, and, in a Paseo that isn't
// ours, the sandboxes' icon.
import type { PluginSidebarItemProps } from "@getpaseo/plugin/client";
import { SidebarFooterIcon, SidebarRow } from "@getpaseo/plugin/client/ui";
import { ActivityIndicator } from "react-native";
import { useProjectsState } from "./data";
import { hasSheet, openNewProject } from "./open";

export function NewProjectItem() {
  return hasSheet() ? <SidebarRow icon="Plus" onPress={() => openNewProject()} /> : null;
}

export function SandboxesItem({ currentScreen, openScreen }: PluginSidebarItemProps) {
  return <SidebarFooterIcon icon="Boxes" active={currentScreen?.screenId === "workspaces"} onPress={() => openScreen({ screenId: "workspaces" })} />;
}

const Spinner = ({ size, color }: { size: number; color: string }) => <ActivityIndicator size={size} color={color} />;

// Nothing while no project is being set up.
export function SettingUpItem({ currentScreen, openScreen, layout }: PluginSidebarItemProps) {
  // The API is on the origin of the web app; the desktop and phone apps have none.
  return layout.platform === "web" ? <SettingUp currentScreen={currentScreen} openScreen={openScreen} /> : null;
}

function SettingUp({ currentScreen, openScreen }: Pick<PluginSidebarItemProps, "currentScreen" | "openScreen">) {
  const pending = useProjectsState().data?.pending.filter((p) => p.state !== "done") ?? [];
  return (
    <>
      {pending.map(({ id, name, state }) => (
        <SidebarRow
          key={id}
          id={id}
          icon={state === "failed" ? "TriangleAlert" : Spinner}
          label={name}
          active={currentScreen?.screenId === "project" && currentScreen.params.id === id}
          onPress={() => openScreen({ screenId: "project", params: { id, name } })}
        />
      ))}
    </>
  );
}
