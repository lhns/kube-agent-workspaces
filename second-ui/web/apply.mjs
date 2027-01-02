// Our changes to upstream's source: exact replacements, each of which must match once, and our
// own files. A release that moved a line stops the build and names it.
// Usage: node apply.mjs <upstream checkout>   (APP_NAME is read from the environment)
import { copyFileSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";

const [, , root] = process.argv;
const ours = new URL("./package/", import.meta.url);
const name = process.env.APP_NAME ?? "";
if (!/^[A-Za-z0-9][A-Za-z0-9 ._-]{0,31}$/.test(name)) throw new Error("APP_NAME: letters, digits, spaces, . _ -");

function sub(file, from, to) {
  const path = join(root, file);
  const text = readFileSync(path, "utf8");
  const found = text.split(from).length - 1;
  if (found !== 1) throw new Error(`${file}: ${found} matches of ${JSON.stringify(from)}`);
  writeFileSync(path, text.replace(from, () => to));
}

// Every occurrence, of which there must be one: for words upstream uses in several places.
function all(file, from, to) {
  const path = join(root, file);
  const text = readFileSync(path, "utf8");
  if (!text.includes(from)) throw new Error(`${file}: no match of ${JSON.stringify(from)}`);
  writeFileSync(path, text.replaceAll(from, () => to));
}

// Removes from the one match of "from" up to the one of "until", which stays.
function cut(file, from, until) {
  const path = join(root, file);
  const text = readFileSync(path, "utf8");
  const [a, b] = [from, until].map((mark) => {
    if (text.split(mark).length !== 2) throw new Error(`${file}: not one match of ${JSON.stringify(mark)}`);
    return text.indexOf(mark);
  });
  if (b <= a) throw new Error(`${file}: ${JSON.stringify(until)} comes first`);
  writeFileSync(path, text.slice(0, a) + text.slice(b));
}

function add(file, as = `apps/web/src/kaw/${file}`, from = ours) {
  const path = join(root, as);
  mkdirSync(dirname(path), { recursive: true });
  copyFileSync(new URL(file, from), path);
}

const web = "apps/web/src";
const runtime = "packages/client-runtime/src";

// The sandboxes are the environments (F2).
const platform = `${web}/connection/platform.ts`;
sub(
  platform,
  `    if (isHostedStaticApp() || isLocalEnvironmentDisabled()) {
      return PlatformConnectionSource.PlatformConnectionSource.of({
        registrations: Stream.empty,`,
  `    if (isHostedStaticApp() || isLocalEnvironmentDisabled()) {
      return PlatformConnectionSource.PlatformConnectionSource.of({
        registrations: sandboxRegistrations,`,
);
sub(
  platform,
  `import { APP_VERSION } from "../branding";`,
  `import { APP_VERSION } from "../branding";
import { sandboxRegistrations } from "../kaw/environments";`,
);

// Each sandbox answers below a path of its own, which addresses must keep.
sub(`${runtime}/environment/endpoint.ts`, `  url.pathname = pathname;`, `  url.pathname = url.pathname.replace(/\\/$/, "") + pathname;`);
sub(
  `${runtime}/rpc/http.ts`,
  `  url.pathname = "/";
  url.search = "";`,
  `  url.pathname = url.pathname.replace(/\\/*$/, "/");
  url.search = "";`,
);
sub(
  `${runtime}/state/assetUrlMinter.ts`,
  `return new URL(relativeUrl, httpBaseUrl).toString();`,
  `return new URL(relativeUrl.replace(/^\\//, "./"), httpBaseUrl).toString();`,
);
sub(
  `${runtime}/state/assets.ts`,
  `new URL(asset.relativeUrl, local.httpBaseUrl).href`,
  `new URL(asset.relativeUrl.replace(/^\\//, "./"), local.httpBaseUrl).href`,
);

// A web worker has its own fetch.
const worker = `${web}/components/files/largeText.worker.ts`;
writeFileSync(join(root, worker), `import "~/kaw/credentials";\n${readFileSync(join(root, worker), "utf8")}`);

// The list of sandboxes, in the sidebar and where nothing is connected (S2 in small).
const chrome = `${web}/components/sidebar/SidebarChrome.tsx`;
sub(
  chrome,
  `            label={gt\`Settings\`}
            onClick={handleSettingsClick}
          />
`,
  `            label={gt\`Settings\`}
            onClick={handleSettingsClick}
          />
          <SandboxesItem />
`,
);
sub(chrome, `export const SidebarChromeFooter =`, `import { SandboxesItem } from "~/kaw/Sandboxes";\nexport const SidebarChromeFooter =`);
sub(`${web}/routes/_chat.index.tsx`, `"../components/HostedEmptyState"`, `"../kaw/NoSandbox"`);

// Our name and mark.
sub(
  chrome,
  `      <T3Wordmark aria-label="T3" className="h-[1cap] w-auto shrink-0" />`,
  `      <T3Wordmark aria-hidden className="h-[1cap] w-auto shrink-0" />`,
);
sub(chrome, `        {"Code"}\n`, `        {${JSON.stringify(name)}}\n`);
add("T3Wordmark.tsx", `${web}/components/T3Wordmark.tsx`);
add("t3WordmarkPath.ts", `${web}/components/t3WordmarkPath.ts`);
add("T3AppIcon.tsx", `${web}/components/T3AppIcon.tsx`);

sub(
  `${web}/components/ui/standalone-page.tsx`,
  `<span className="text-lg font-medium tracking-tight">Code</span>`,
  `<span className="text-lg font-medium tracking-tight">{${JSON.stringify(name)}}</span>`,
);

// Pages for what is off in a sandbox or isn't ours: sharing, devices, the browser, "Wrapped".
const search = `${web}/components/settings/settingsSearch.ts`;
sub(search, `      "/settings/browser",\n      "/settings/devices",\n`, ``);
// Nor the page of environments: they are the sandboxes, which have their own (its route leads there).
sub(search, `"/settings/connections", "/settings/access", "/settings/secrets"`, `"/settings/secrets"`);
sub(
  search,
  `  return items.filter(\n    (item) =>\n      (!item.cloudOnly`,
  `  return items.filter(\n    (item) =>\n      item.to !== "/settings/connections" &&\n      (!item.cloudOnly`,
);
sub(search, `  return settingsForThisPlatform(items)\n`, `  return settingsForThisPlatform(items.filter((item) => item.to !== "/settings/connections"))\n`);
sub(
  chrome,
  `          <SidebarUtilityItem
            icon={
              <>
                <GiftIcon />
                {isWrappedUnopened ? (
                  <span
                    aria-hidden
                    className="absolute right-1 top-1 size-2 rounded-full bg-primary ring-2 ring-sidebar"
                  />
                ) : null}
              </>
            }
            label={gt\`Wrapped 2026\`}
            onClick={handleWrappedClick}
          />
`,
  ``,
);
sub(
  `${web}/components/CommandPalette.tsx`,
  `  actionItems.push({
    kind: "action",
    value: "action:wrapped",
    searchTerms: ["wrapped", "year", "recap", "review", "2026", "stats", "share"],
    title: gt\`Open Wrapped 2026\`,
    icon: <GiftIcon className={ITEM_ICON_CLASS} />,
    run: async () => {
      await navigate({ to: "/wrapped" });
    },
  });
`,
  ``,
);

const about = `${web}/components/settings/SettingsPanels.tsx`;
sub(about, `        <MobileAppSettingsRow />\n`, ``);
// No update check of upstream's hosted app: ours changes with the chart.
sub(about, `        {isElectron || HOSTED_APP_CHANNEL ? (\n          <AboutVersionSection />`, `        {isElectron ? (\n          <AboutVersionSection />`);
sub(about, `      <SettingsSection id="legal" title={gt\`Legal\`}>`, `      <Based />\n      <SettingsSection id="legal" title={gt\`Legal\`}>`);
sub(about, `export function AboutSettingsPanel() {`, `import { Based } from "~/kaw/About";\nexport function AboutSettingsPanel() {`);

// Upstream's privacy policy is about upstream's service.
cut(about, `        <SettingsRow\n          {...setting("privacy-policy")}`, `        <SettingsRow\n          {...setting("open-source-licenses")}`);

for (const file of [
  "api.ts",
  "credentials.ts",
  "environments.ts",
  "projects.ts",
  "ui.tsx",
  "Sandboxes.tsx",
  "SandboxDialogs.tsx",
  "Accounts.tsx",
  "AccountDialogs.tsx",
  "GitAccounts.tsx",
  "SignIn.tsx",
  "removal.tsx",
  "picker.tsx",
  "restart.tsx",
  "asked.tsx",
  "newProject.tsx",
  "NoSandbox.tsx",
  "About.tsx",
  "Setup.tsx",
  "setupOn.tsx",
]) add(file);

// Our pages, among the settings. Their routes are files, which the build finds.
for (const page of ["sandboxes", "accounts", "setup", "connections"]) add(`routes/_chat.settings.${page}.tsx`, `${web}/routes/_chat.settings.${page}.tsx`);
sub(search, `  | "/settings/secrets"\n`, `  | "/settings/secrets"\n  | "/settings/sandboxes"\n  | "/settings/accounts"\n  | "/settings/setup"\n`);
sub(search, `  "/settings/secrets": msg("Secrets"),\n`, `  "/settings/secrets": msg("Secrets"),\n  "/settings/sandboxes": msg("Sandboxes"),\n  "/settings/accounts": msg("Accounts"),\n  "/settings/setup": msg("My setup"),\n`);
sub(search, `  {\n    heading: msg("Code"),`, `  {\n    heading: msg("Platform"),\n    paths: ["/settings/sandboxes", "/settings/accounts", "/settings/setup"],\n  },\n  {\n    heading: msg("Code"),`);
sub(search, `  "/settings/secrets": null,\n`, `  "/settings/secrets": null,\n  "/settings/sandboxes": null,\n  "/settings/accounts": null,\n  "/settings/setup": null,\n`);
const nav = `${web}/components/settings/SettingsSidebarNav.tsx`;
sub(nav, `  "/settings/secrets": KeyRoundIcon,\n`, `  "/settings/secrets": KeyRoundIcon,\n  "/settings/sandboxes": ServerIcon,\n  "/settings/accounts": KeyRoundIcon,\n  "/settings/setup": SlidersHorizontalIcon,\n`);
sub(nav, `  KeyRoundIcon,\n  MicIcon,\n`, `  KeyRoundIcon,\n  SlidersHorizontalIcon,\n  MicIcon,\n`);
// No menu entry for a page that the server doesn't have (a gateway from before "My setup").
sub(
  nav,
  `  const navGroups = settingsNavGroups(useHasSecretProvidersEnvironment());\n`,
  `  const setupOffered = useSetupOffered();
  const navGroups = settingsNavGroups(useHasSecretProvidersEnvironment()).map((group) => ({
    ...group,
    paths: group.paths.filter((path) => path !== "/settings/setup" || setupOffered),
  }));\n`,
);
writeFileSync(
  join(root, nav),
  `import { useSetupOffered } from "../../kaw/setupOn";\n${readFileSync(join(root, nav), "utf8")}`,
);
// They are about no one environment.
sub(`${web}/components/settings/SettingsScopeSentence.tsx`, `  "/settings/about",\n`, `  "/settings/about",\n  "/settings/sandboxes",\n  "/settings/accounts",\n  "/settings/setup",\n`);

// One dialog removes a project and, ticked, the sandbox left without one (P3).
const removal = `${web}/hooks/useRemoveProjectMembers.ts`;
sub(
  removal,
  `    const api = readLocalApi();
    if (!api) return false;

`,
  ``,
);
sub(
  removal,
  `    const confirmed = await settlePromise(() =>
      api.dialogs.confirm(confirmationMessage, { variant: "destructive" }),
    );
    if (confirmed._tag === "Failure" || !confirmed.value) return false;
`,
  `    const confirmed = await settlePromise(() => confirmRemoval(confirmationMessage, members));
    if (confirmed._tag === "Failure" || !confirmed.value) return false;
`,
);
sub(
  removal,
  `    return isWholeGroup && !hasOtherMembers;\n`,
  `    await confirmed.value();
    return isWholeGroup && !hasOtherMembers;\n`,
);
sub(removal, `import { readLocalApi } from "../localApi";\n`, `import { confirmRemoval } from "../kaw/removal";\n`);

// Where the model is chosen, "Manage accounts" leads to our page (A4).
const composer = `${web}/components/chat/ChatComposer.tsx`;
sub(composer, `        onAddProvider={canAddProvider ? openAddProvider : undefined}\n`, `        onAddProvider={manageAccounts}\n`);
sub(
  composer,
  `  const openAddProvider = useStableCallback(() => setAddProviderRequest({ environmentId }));\n`,
  `  const openAddProvider = useStableCallback(() => setAddProviderRequest({ environmentId }));
  const manageAccounts = useManageAccounts();\n`,
);
sub(composer, `gt\`Enable a provider in Settings\`\n`, `gt\`No model is available here\`\n`);
sub(composer, `gt\`Enable a provider in Settings to send a message\``, `gt\`No model is available here\``);
sub(composer, `export const ChatComposer`, `import { useManageAccounts } from "~/kaw/picker";\nexport const ChatComposer`);
const rail = `${web}/components/chat/ModelPickerSidebar.tsx`;
sub(rail, `aria-label={m(msg("Add provider"))}`, `aria-label={m(msg("Manage accounts"))}`);
sub(rail, `<T>Add provider</T>`, `<T>Manage accounts</T>`);
// Nothing is signed in: one button, and no models that can't work (A7).
const controls = `${web}/components/chat/ComposerControlsBar.tsx`;
sub(controls, `  return showProviderUnavailable ? (\n    <ComposerControl\n`, `  return showProviderUnavailable ? (\n    <NoAccount>\n    <ComposerControl\n`);
sub(
  controls,
  `gt\`No provider available\`}\n    </ComposerControl>\n`,
  `gt\`No provider available\`}\n    </ComposerControl>\n    </NoAccount>\n`,
);
writeFileSync(join(root, controls), `import { NoAccount } from "~/kaw/picker";\n${readFileSync(join(root, controls), "utf8")}`);

// New project is our dialog, from wherever upstream offers to add one (P1).
const bus = `${web}/commandPaletteBus.ts`;
sub(
  bus,
  `export function openCommandPalette(detail: CommandPaletteOpenDetail = {}): void {\n`,
  `export function openCommandPalette(detail: CommandPaletteOpenDetail = {}): void {
  if (detail.open === "add-project") return openNewProject();\n`,
);
sub(bus, `import type { DraftId } from "./composerDraftStore";\n`, `import type { DraftId } from "./composerDraftStore";\nimport { openNewProject } from "./kaw/newProject";\n`);
const palette = `${web}/components/CommandPalette.tsx`;
sub(
  palette,
  `    keepOpen: true,
    run: async () => {
      openAddProjectFlow();
    },`,
  `    run: async () => {
      openNewProject();
    },`,
);
writeFileSync(join(root, palette), `import { openNewProject } from "~/kaw/newProject";\n${readFileSync(join(root, palette), "utf8")}`);
const app = `${web}/routes/__root.tsx`;
sub(app, `      <AddProjectToMachineDialogHost />\n`, `      <AddProjectToMachineDialogHost />\n      <NewProjectHost />\n`);
writeFileSync(join(root, app), `import { NewProjectHost } from "~/kaw/newProject";\n${readFileSync(join(root, app), "utf8")}`);
// The projects being set up, above the sidebar's buttons, with a spinner (P1).
const sidebar = `${web}/components/Sidebar.tsx`;
sub(sidebar, `      <SidebarChromeFooter isElectron={isElectron} />\n`, `      <PendingProjects />\n      <SidebarChromeFooter isElectron={isElectron} />\n`);
writeFileSync(join(root, sidebar), `import { PendingProjects } from "~/kaw/asked";\n${readFileSync(join(root, sidebar), "utf8")}`);
// Sandboxes to restart, where a chat's sandbox is chosen.
const hero = `${web}/components/chat/DraftHeroHeadline.tsx`;
sub(
  hero,
  `          <span className="min-w-0 truncate">{gt\`In group \${{ name: groupName }}\`}</span>
        </p>
      )}
`,
  `          <span className="min-w-0 truncate">{gt\`In group \${{ name: groupName }}\`}</span>
        </p>
      )}
      <Outdated />
`,
);
writeFileSync(join(root, hero), `import { Outdated } from "~/kaw/restart";\n${readFileSync(join(root, hero), "utf8")}`);

// The one confirm that says what it does on its button: removing a project.
const confirms = `${web}/confirmDialog.ts`;
sub(confirms, `  readonly details?: ReactNode;\n};`, `  readonly details?: ReactNode;\n  readonly confirmLabel?: string;\n};`);
sub(confirms, `  readonly details: ReactNode;\n};`, `  readonly details: ReactNode;\n  readonly confirmLabel: string | undefined;\n};`);
sub(confirms, `details } = next;`, `details, confirmLabel } = next;`);
sub(confirms, `initialFocus, details });`, `initialFocus, details, confirmLabel });`);
sub(confirms, `          details: options?.details,\n`, `          details: options?.details,\n          confirmLabel: options?.confirmLabel,\n`);
sub(
  `${web}/components/ConfirmDialogHost.tsx`,
  `            <Button variant={confirmVariant} onClick={onConfirm}>\n              <T>Confirm</T>`,
  `            <Button variant={confirmVariant} onClick={onConfirm}>\n              {(state.status !== "idle" && state.confirmLabel) || <T>Confirm</T>}`,
);
sub(`${web}/kaw/removal.tsx`, `{APP}`, name);

// "Add project" opens our New project: one name for it. And a sandbox is called one.
for (const file of [
  "components/chat/DraftHeroHeadline.tsx",
  "components/Sidebar.tsx",
  "components/settings/ProjectsSettings.tsx",
  "components/NoProjectsHero.tsx",
  "components/pullRequest/PullRequestListEmptyState.tsx",
  "components/CommandPalette.tsx",
  "components/sidebar/SidebarProjectScopeMenu.tsx",
  "components/sidebar/SidebarFolderDrop.tsx",
]) all(`${web}/${file}`, "Add project", "New project");
for (const file of [
  "components/chat/DraftHeroHeadline.tsx",
  "components/NoProjectsHero.tsx",
  "components/pullRequest/PullRequestListEmptyState.tsx",
  "components/issue/IssuesPage.tsx",
  "components/settings/ProjectSettingsPanel.tsx",
  "components/settings/AcpSessionManagementSection.tsx",
]) all(`${web}/${file}`, "Add a project", "Create a project");
for (const file of [
  "components/settings/SettingsScopeSentence.tsx",
  "components/sidebar/SidebarEnvironmentFilter.tsx",
  "components/sidebar/SidebarProjectScopeMenu.tsx",
  "components/usage/UsagePage.tsx",
  "components/usage/UsagePriceOverrides.tsx",
]) all(`${web}/${file}`, "All environments", "All sandboxes");

// The rest of the picker of what settings apply to.
const scope = `${web}/components/settings/SettingsScopeSentence.tsx`;
for (const [from, to] of [
  ["Environment scope", "Sandbox scope"],
  ["Unavailable environment", "Unavailable sandbox"],
  ["No environments", "No sandboxes"],
  ["Search environments", "Search sandboxes"],
]) all(scope, `gt\`${from}\``, `gt\`${to}\``);

// The rules Paseo's plugin has too (plugin/), in the same folders, so that their imports hold.
for (const file of [
  "client/api.ts",
  "client/model.ts",
  "client/account/model.ts",
  "client/account/vendors.ts",
  "client/signin/signin.ts",
  "client/setup/model.ts",
  "shared/project-rules.ts",
]) add(file, `${web}/kaw/rules/${file}`, new URL("./rules/", import.meta.url));
console.log("applied");
