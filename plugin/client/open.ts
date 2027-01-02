// Going from our screens to other places in Paseo, and what only Paseo or the plugin itself can
// do, lent to the screens when they start.
import type { PluginClientContext, PluginPaseoApi } from "@getpaseo/plugin/client";
import { hideHost, placeOf, type Store } from "./model";

// What Paseo's web app has on top of the plugin SDK's types, which leave the DOM out.
declare const window: { location: { pathname: string; search: string }; dispatchEvent(event: object): void };
declare const Event: new (type: string) => object;
declare const localStorage: Store | undefined;
declare const sessionStorage: Store | undefined;

// Per tab, and kept over a reload.
export const store = () => (typeof sessionStorage === "undefined" ? undefined : sessionStorage);

// Which of our screens is in front, in any of the copies Paseo keeps of them.
export const place = () => placeOf(window.location.pathname, window.location.search);
export const onScreen = () => place() !== null;

// Takes a sandbox's projects out of the sidebar, or lets them back.
export function hideSandbox(serverID: string, hide: boolean): void {
  hideHost(typeof localStorage === "undefined" ? undefined : localStorage, serverID, hide, Date.now());
  window.dispatchEvent(new Event("kaw-hidden-hosts"));
}

let projects: PluginPaseoApi["projects"] | undefined;
let client: Pick<PluginClientContext, "openScreen" | "openSettings"> | undefined;
export function lend(lent: PluginClientContext): void {
  projects = lent.paseo.projects;
  client = lent;
}

// The Sandboxes page, at the card of this sandbox if one is named.
export const openSandboxes = (show?: string) =>
  // `at`: the same card again is another visit.
  client?.openScreen({ screenId: "workspaces", ...(show ? { params: { show, at: String(Date.now()) } } : {}) });
export const openAccounts = () => client?.openSettings("accounts");

// What My setup is to show when it opens next: "script", from a sandbox's card.
let wanted: string | undefined;
// A page that Paseo kept has to hear of it.
const asked = new Set<() => void>();
export const openSetup = (view?: string) => {
  wanted = view;
  client?.openSettings("setup");
  for (const heard of asked) heard();
};
export const onWanted = (heard: () => void) => {
  asked.add(heard);
  return () => void asked.delete(heard);
};
export const takeWanted = () => {
  const view = wanted;
  wanted = undefined;
  return view;
};
export const openProjectPage = (id: string, name: string) => client?.openScreen({ screenId: "project", params: { id, name } });

export const projectRef = (hostId: string, id: string) => ({ kind: "project" as const, key: `${hostId}/${id}`, hostId, id });

// Paseo's "New workspace" page with the project chosen, where its first task is typed. False while
// Paseo doesn't know the project yet.
export function compose(hostId: string, id: string): boolean {
  try {
    // Paseo reads only the host and the project from a reference.
    projects?.ref(projectRef(hostId, id)).open();
    return Boolean(projects);
  } catch {
    return false;
  }
}

// Our Paseo's sheet for a new project (patches/paseo/0015). Without it there is none to open.
let sheet = false;
let openSheet: ((sandbox?: string) => void) | undefined;
export function lendSheet(supported: boolean): void {
  sheet = supported;
}
export function lendOpen(open: (sandbox?: string) => void): void {
  openSheet = open;
}
export const hasSheet = () => sheet;
export const openNewProject = (sandbox?: string) => openSheet?.(sandbox);
