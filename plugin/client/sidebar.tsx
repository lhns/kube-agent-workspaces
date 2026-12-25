// Our rows in Paseo's sidebar: a new project, the sandboxes, and the projects being set up.
import type { PluginSidebarItemProps } from "@getpaseo/plugin/client";
import { SidebarRow } from "@getpaseo/plugin/client/ui";
import { useSyncExternalStore } from "react";
import { ActivityIndicator } from "react-native";
import { newProjects, onNewProjects } from "./model";
import { store } from "./open";

export function NewProjectItem({ openScreen }: PluginSidebarItemProps) {
  // The Sandboxes screen opens its dialog for a new value of `new`.
  return <SidebarRow icon="Plus" onPress={() => openScreen({ screenId: "workspaces", params: { new: String(Date.now()) } })} />;
}

export function SandboxesItem({ currentScreen, openScreen }: PluginSidebarItemProps) {
  return <SidebarRow icon="Boxes" active={currentScreen?.screenId === "workspaces"} onPress={() => openScreen({ screenId: "workspaces" })} />;
}

const Spinner = ({ size, color }: { size: number; color: string }) => <ActivityIndicator size={size} color={color} />;

// Nothing while no project is being set up.
export function SettingUpItem({ currentScreen, openScreen }: PluginSidebarItemProps) {
  // Names have no spaces. (The list itself changes each second while something waits.)
  const names = useSyncExternalStore(onNewProjects, () =>
    newProjects(store())
      .map((project) => project.name)
      .join(" "),
  );
  return (
    <>
      {names
        .split(" ")
        .filter(Boolean)
        .map((name) => (
          <SidebarRow
            key={name}
            id={name}
            icon={Spinner}
            label={name}
            active={currentScreen?.screenId === "project" && currentScreen.params.name === name}
            onPress={() => openScreen({ screenId: "project", params: { name } })}
          />
        ))}
    </>
  );
}
