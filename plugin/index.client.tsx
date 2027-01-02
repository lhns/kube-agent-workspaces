import type { PluginClientContext } from "@getpaseo/plugin/client";
import { ModelAccounts, type PickerProps } from "./client/account/picker";
import { AccountsSettings } from "./client/account/screen";
import { api } from "./client/data";
import { SetupSettings } from "./client/setup/page";
import { lendModelAccounts, SignInItem } from "./client/composer";
import type { ComponentType } from "react";
import { NewProject, type NewProjectProps } from "./client/new-project";
import { hasSheet, lend, lendSheet } from "./client/open";
import { ProjectScreen } from "./client/project";
import { WorkspacesScreen } from "./client/screen";
import { NewProjectItem, SandboxesItem, SettingUpItem } from "./client/sidebar";

export default function contribute(client: PluginClientContext) {
  client.addScreen({ id: "workspaces", title: "Sandboxes", Component: WorkspacesScreen });
  client.addScreen({ id: "project", title: (params) => params.name ?? "Project", Component: ProjectScreen });
  client.addSidebarHeaderItem({ id: "new-project", title: "New project", Component: NewProjectItem });
  client.addSidebarHeaderItem({ id: "setting-up", title: "Projects being set up", Component: SettingUpItem });
  client.addSettingsScreen({ id: "accounts", title: "Accounts", icon: "CircleUser", Component: AccountsSettings });
  // There at once, so that its address works from the start, and taken away again where the server
  // has no setup (a gateway from before). Anything else that goes wrong, the page says itself.
  const removeSetup = client.addSettingsScreen({ id: "setup", title: "My setup", icon: "SlidersHorizontal", Component: SetupSettings });
  void api.setup().catch((error: { code?: string }) => {
    if (error?.code === "not_found") removeSetup();
  });
  client.addComposerItem({ id: "sign-in", Component: SignInItem });
  // Our Paseo's (patches/paseo/0013); without it the picker and the sign-in control stay.
  const { addModelAccounts } = client as PluginClientContext & {
    addModelAccounts?(contribution: { id: string; Component: ComponentType<PickerProps> }): void;
  };
  lendModelAccounts(Boolean(addModelAccounts));
  addModelAccounts?.call(client, { id: "accounts", Component: ModelAccounts });
  // Our Paseo's (patches/paseo/0015); without it there is no sheet for a new project.
  const { addNewProject } = client as PluginClientContext & {
    addNewProject?(contribution: { id: string; Component: ComponentType<NewProjectProps> }): void;
  };
  lendSheet(Boolean(addNewProject));
  addNewProject?.call(client, { id: "new-project", Component: NewProject });
  // Our Paseo has the sandboxes in its Hosts menu (patches/paseo/0020); another gets an icon.
  if (!addNewProject) client.addSidebarFooterIcon({ id: "workspaces", title: "Sandboxes", Component: SandboxesItem });
  lend(client);
  return () => {};
}
