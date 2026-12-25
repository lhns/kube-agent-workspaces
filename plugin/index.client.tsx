import type { PluginClientContext } from "@getpaseo/plugin/client";
import { SignInItem } from "./client/composer";
import { drive } from "./client/driver";
import { lendProjects } from "./client/open";
import { ProjectScreen } from "./client/project";
import { WorkspacesScreen } from "./client/screen";
import { NewProjectItem, SandboxesItem, SettingUpItem } from "./client/sidebar";

export default function contribute(client: PluginClientContext) {
  client.addScreen({ id: "workspaces", title: "Sandboxes", Component: WorkspacesScreen });
  client.addScreen({ id: "project", title: (params) => params.name ?? "Project", Component: ProjectScreen });
  client.addSidebarHeaderItem({ id: "new-project", title: "New project", Component: NewProjectItem });
  client.addSidebarHeaderItem({ id: "workspaces", title: "Sandboxes", Component: SandboxesItem });
  client.addSidebarHeaderItem({ id: "setting-up", title: "Projects being set up", Component: SettingUpItem });
  client.addComposerItem({ id: "sign-in", Component: SignInItem });
  lendProjects(client.paseo.projects);
  return drive();
}
