// What a project may be called and where it goes. No imports: the second interface's web app is
// built with this file too (second-ui/web).

export type ProjectKind = "folder" | "clone" | "existing";

interface Asked {
  sandbox: string;
  kind: ProjectKind;
  // Left empty with a repository: the repository's name.
  name: string;
  url?: string | undefined;
  branch?: string | undefined;
}

// The folder a repository is cloned into, as Paseo names it.
export function repositoryName(url: string): string {
  const path = url.trim().replace(/\/+$/, "");
  return path.slice(path.lastIndexOf("/") + 1).replace(/\.git$/, "");
}

// A name as a folder or a sandbox can have it; "" if nothing is left of it.
export function slug(name: string, longest = 25): string {
  return name
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^[^a-z]+/, "")
    .slice(0, longest)
    .replace(/-+$/, "");
}

export function freeName(wanted: string, taken: (name: string) => boolean): string {
  let name = wanted;
  for (let n = 2; taken(name); n++) name = `${wanted}-${n}`;
  return name;
}

// Why these can't be added, as the dialog says it, or "".
export function checkProject({ kind, name, url = "", branch = "" }: Pick<Asked, "kind" | "name" | "url" | "branch">): string {
  // No "@" before the path: a token in an address would be kept and logged.
  const address = /^https:\/\/[^\s/?#@]+\/[^\s?#]*[^\s?#/][^\s?#]*$/i;
  // The folder is named after its end, which mustn't lead out of /workspace.
  if ((kind === "clone" || url.trim()) && (!address.test(url.trim()) || /^\.{0,2}$/.test(repositoryName(url)))) {
    return "Use the address you clone from, starting with https://";
  }
  if (/^-|\s/.test(branch.trim())) return "This isn't a branch name.";
  const given = name.trim();
  if (!given && kind !== "clone") return "Give the project a name.";
  if (given.length > 100) return "Use a name of at most 100 characters.";
  // Without a repository the folder is named after it.
  if (kind === "existing" && !url && /[/\\]|^\./.test(given)) return "Use a name without / or \\ that doesn't start with a dot.";
  return "";
}

// What the project is called and its folder below /workspace, or why that sandbox can't take it.
// The server decides; the dialog asks first, so that no sandbox is started for nothing.
export function placeFor(
  { sandbox, kind, name, url = "" }: Pick<Asked, "sandbox" | "kind" | "name" | "url">,
  known: readonly { name: string; path: string }[],
  // Those of this sandbox that are not done: the done ones are among the known.
  pending: readonly { name: string; folder: string }[],
): { name: string; folder: string } | { error: string } {
  const address = url.trim();
  const called = name.trim() || repositoryName(address);
  const takenFolder = (f: string) => known.some((k) => k.path === `/workspace/${f}`) || pending.some((p) => p.folder === f);
  const already = (n: string) => `${sandbox} already has a project named ${n}. `;
  if (known.some((k) => k.name === called) || pending.some((p) => p.name === called)) {
    return { error: already(called) + (kind === "clone" ? "Choose another sandbox." : "Choose another name or another sandbox.") };
  }
  const folder = kind === "folder" ? freeName(slug(called) || "project", takenFolder) : address ? repositoryName(address) : called;
  return takenFolder(folder) ? { error: `${already(folder)}Choose another sandbox.` } : { name: called, folder };
}
