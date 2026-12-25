import type { PluginClientContext } from "@getpaseo/plugin/client";
import { ModelAccounts, type PickerProps } from "./client/account/picker";
import { AccountsSettings } from "./client/account/screen";
import { lendModelAccounts, SignInItem } from "./client/composer";
import type { ComponentType } from "react";
import { drive } from "./client/driver";
import { lendProjects, lendSettings } from "./client/open";
import { ProjectScreen } from "./client/project";
import { WorkspacesScreen } from "./client/screen";
import { NewProjectItem, SandboxesItem, SettingUpItem } from "./client/sidebar";

export default function contribute(client: PluginClientContext) {
  client.addScreen({ id: "workspaces", title: "Sandboxes", Component: WorkspacesScreen });
  client.addScreen({ id: "project", title: (params) => params.name ?? "Project", Component: ProjectScreen });
  client.addSidebarHeaderItem({ id: "new-project", title: "New project", Component: NewProjectItem });
  client.addSidebarHeaderItem({ id: "setting-up", title: "Projects being set up", Component: SettingUpItem });
  client.addSidebarFooterItem({ id: "workspaces", title: "Sandboxes", Component: SandboxesItem });
  client.addSettingsScreen({ id: "accounts", title: "Accounts", icon: "CircleUser", Component: AccountsSettings });
  client.addComposerItem({ id: "sign-in", Component: SignInItem });
  // Our Paseo's (patches/paseo/0013); without it the picker and the sign-in control stay.
  const { addModelAccounts } = client as PluginClientContext & {
    addModelAccounts?(contribution: { id: string; Component: ComponentType<PickerProps> }): void;
  };
  lendModelAccounts(Boolean(addModelAccounts));
  addModelAccounts?.call(client, { id: "accounts", Component: ModelAccounts });
  lendProjects(client.paseo.projects);
  lendSettings((id) => client.openSettings(id));
  return drive();
}
