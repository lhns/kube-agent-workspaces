// The gateway's user API (docs/user-api.md), on the origin that served the app. It holds no
// credential: the browser's sign-in cookie does that. Nothing here decides what is allowed.

export interface Cost {
  spend: string;
  budget: string;
}

export interface Me {
  name: string;
  csrf: string;
  cost?: Cost;
}

export type Phase = "Off" | "Starting" | "Running" | "Stopping" | "Error";

export interface Workspace {
  name: string;
  repository: { url: string; ref?: string } | null;
  profile: string;
  storage: string;
  grants: string[];
  // The hosts opened for reading with git. A gateway from before doesn't say.
  gitServers?: string[];
  // The Git accounts it uses, one per server. A gateway from before doesn't say.
  gitAccounts?: string[];
  powerState: "On" | "Off";
  phase: Phase;
  message: string;
  // A quota or the cluster has no room for it yet; the message says which.
  waitsForRoom?: boolean;
  serverID: string;
  createdAt: string;
  // The last start could not clone the repository.
  repositoryMissing?: boolean;
  cost?: Cost;
  // "restart": the running sandbox is from before the second interface was switched on.
  secondUI?: "restart";
  // Those asked for and not taken off the list yet (ADR 0041). A gateway from before doesn't say.
  projects?: AskedProject[];
  // It gets the user's own setup (ADR 0046). A gateway from before doesn't say, and then there is
  // no switch.
  useSetup?: boolean;
  // The running sandbox is to have the setup and can't.
  setup?: "restart" | "image";
}

// A project asked of the platform (docs/research/projects-api.md).
export interface NewProject {
  kind: "folder" | "clone" | "existing";
  // Left out with a repository: the repository's name.
  name?: string;
  url?: string;
  branch?: string;
}

export interface AskedProject {
  id: string;
  kind: NewProject["kind"];
  name: string;
  folder: string;
  // Where a server in the sandbox has it.
  path: string;
  url?: string;
  branch?: string;
  createdAt: string;
}

export interface Project extends AskedProject {
  state: "waiting" | "working" | "done" | "failed";
  // Done, but the branch wasn't there.
  noBranch?: boolean;
  // "text" comes from the sandbox and is shown as text only.
  failure?: { code: string; message: string; text?: string };
}

export interface Projects {
  projects: Project[];
  // False: the sandbox didn't answer, and every state says "waiting".
  answered: boolean;
  problem?: "restart" | "image";
}

// What a sandbox is given along with a project.
export interface ProjectAccess {
  gitServers?: string[];
  gitAccounts?: string[];
}

// A disk kept from a deleted workspace, under that workspace's name.
export interface Disk {
  name: string;
  storage: string;
  createdAt: string;
  // When it is deleted for good; absent if it stays.
  deletesAt?: string;
  repository?: { url: string; ref?: string };
  // What the sandbox last had, which a restore keeps.
  useSetup?: boolean;
}

export interface Options {
  profiles: { name: string; storage: string }[];
  grants: { name: string; hosts: string[] }[];
  // A gateway from before doesn't say.
  maxNameLength?: number;
  // After how many days a kept disk is deleted; absent if disks are kept for ever.
  keptDiskDays?: number;
}

// A subscription or API key of the user's, for all their sandboxes. Its key is never sent back.
export interface Account {
  id: string;
  provider: string;
  label: string;
  models: string[];
  // The agents it is offered in.
  harnesses: string[];
  // "vendor": billed to the user by the vendor; "plan": covered by the subscription.
  billing: string;
  phase: "Pending" | "Ready" | "Failed";
  message: string;
  createdAt: string;
  cost?: { spend: string };
}

// An account on a Git server (ADR 0035). Its token is never sent back.
export interface GitAccount {
  id: string;
  // "git": any server that is neither GitHub nor Forgejo; it can't be searched.
  kind: "github" | "forgejo" | "git";
  // "https://host", with the port if it isn't 443.
  server: string;
  login: string;
  // The token was pasted, not got by signing in.
  pasted: boolean;
  // The server refused it when it was last used here.
  signInNeeded: boolean;
  createdAt: string;
}

// A repository that one of the Git accounts found.
export interface FoundRepository {
  id: string;
  account: string;
  nameWithOwner: string;
  description: string;
  visibility: string;
  updatedAt: string;
  cloneUrl: string;
  canPush: boolean;
}

export interface SearchProblem {
  account: string;
  code: string;
  text: string;
}

// What an account can be of.
export interface Vendor {
  id: string;
  label: string;
  billing: string;
  models: string[];
  harnesses: string[];
  defaultHarnesses: string[];
}

export interface Accounts {
  enabled: boolean;
  providers: Vendor[];
  accounts: Account[];
  // Running sandboxes that get the accounts at their next start.
  restartNeeded: string[];
  // The providers one can sign in to instead of pasting; a gateway without the service says none.
  signIn?: string[];
  // The accounts on Git servers; a gateway from before doesn't say.
  git?: { signIn: boolean; accounts: GitAccount[] };
}

// How far a sign-in to an account is (ADR 0032).
export interface SignInState {
  id: string;
  state: "starting" | "waiting" | "checking" | "done" | "failed";
  // The vendor's page, where the code is.
  link?: string;
  // GitHub's: what to type on its page.
  userCode?: string;
  codeRefused?: boolean;
  account?: string;
  message?: string;
}

// A new account under this name, or a new token for one.
export type SignInFor = { provider: string; label?: string } | { provider: string; account: string };

export interface TestResult {
  result: string;
  message: string;
}

export interface NewWorkspace {
  name: string;
  repository?: { url: string; ref?: string };
  profile?: string;
  storage?: string;
  grants?: string[];
  gitServers?: string[];
  gitAccounts?: string[];
  // Takes over the kept disk of this name, with its repository.
  restore?: boolean;
  // Made as soon as the sandbox runs, in the same request.
  project?: NewProject;
  // Left out is on, and what the disk last had with "restore".
  useSetup?: boolean;
}

export interface Change {
  powerState?: "On" | "Off";
  storage?: string;
  grants?: string[];
  gitServers?: string[];
  gitAccounts?: string[];
  useSetup?: boolean;
}

// The user's own setup (docs/user-api.md, "My setup"). Paths are below the home, without "~/".
export interface SetupFile {
  path: string;
  // Either this or a link to another place of the home.
  content?: string;
  link?: string;
  executable?: boolean;
  // Stands for what it holds: a change names the one it was made of.
  version: string;
  changedAt?: string;
}

export interface SetupScript {
  content: string;
  version: string;
  changedAt?: string;
}

export interface Setup {
  // Of all of it: what a sandbox has applied, and what "run" names.
  version: string;
  size: number;
  limit: number;
  // A start for the instructions.
  example: string;
  files: SetupFile[];
  script?: SetupScript;
}

export interface PutSetupFile {
  path: string;
  // Where it was before.
  from?: string;
  // Of the file that is changed; left out to add one.
  version?: string;
  content?: string;
  link?: string;
  executable?: boolean;
}

export interface SetupSaved {
  version: string;
  size: number;
  file?: { path: string; version: string; changedAt?: string };
  script?: { version: string; changedAt?: string };
}

export interface KeptFile {
  path: string;
  why: "there" | "changed" | "deleted" | "blocked";
  // Names what is there now.
  seen: string;
}

export interface ScriptRun {
  state: "running" | "done" | "failed" | "killed" | "interrupted";
  since?: string;
  seconds: number;
  // From the sandbox: text only.
  output: string;
}

// What a sandbox says about the setup in it. All but "answered" and "problem" are its own words.
export interface SandboxSetup {
  answered: boolean;
  version: string;
  full: boolean;
  kept: KeptFile[];
  script?: ScriptRun;
  problem?: "restart" | "image";
}

// What a typed repository address leads to, as far as the gateway says.
export interface GitCheck {
  host: string;
  state: "open" | "login" | "private" | "moved" | "unreachable";
  // The other server, with "moved".
  to?: string;
}

export interface Reply {
  status: number;
  // "opaqueredirect" for a redirect, which is how a sign-in proxy answers.
  type: string;
  headers: { get(name: string): string | null };
  json(): Promise<unknown>;
}

export type Fetch = (
  url: string,
  init: { method: string; headers: Record<string, string>; body?: string; credentials: "same-origin"; redirect: "manual" },
) => Promise<Reply>;

export class ApiError extends Error {
  // True when only signing in again helps.
  readonly signedOut: boolean;
  // The gateway's, such as "not_found".
  readonly code: string | undefined;
  // The field of the request that is wrong or missing, where the gateway names one.
  readonly field: string | undefined;
  constructor(message: string, signedOut = false, code?: string, field?: string) {
    super(message);
    this.signedOut = signedOut;
    this.code = code;
    this.field = field;
  }
}

export const SIGNED_OUT = "Your sign-in has ended. Reload the page to sign in again.";
const UNREACHABLE = "The server can't be reached. Check your connection and try again.";
const UNEXPECTED = "The server didn't answer as expected. Try again in a moment.";

const base = "/.kaw/api/v1/";

export function createApi(fetch: Fetch) {
  async function request<T>(method: string, path: string, body?: unknown, csrf?: string): Promise<T> {
    const headers: Record<string, string> = { Accept: "application/json" };
    if (csrf !== undefined) headers["X-Kaw-CSRF"] = csrf;
    if (body !== undefined) headers["Content-Type"] = "application/json";
    let reply: Reply;
    try {
      reply = await fetch(base + path, {
        method,
        headers,
        credentials: "same-origin",
        redirect: "manual",
        ...(body === undefined ? {} : { body: JSON.stringify(body) }),
      });
    } catch {
      throw new ApiError(UNREACHABLE);
    }
    if (reply.type === "opaqueredirect" || reply.status === 401) throw new ApiError(SIGNED_OUT, true);
    const ok = reply.status >= 200 && reply.status < 300;
    // Anything but JSON is not the gateway: a sign-in page, or a proxy's error page.
    if (!reply.headers.get("Content-Type")?.includes("json")) {
      throw ok ? new ApiError(SIGNED_OUT, true) : new ApiError(UNEXPECTED);
    }
    let data: unknown;
    try {
      data = await reply.json();
    } catch {
      throw new ApiError(UNEXPECTED);
    }
    if (!ok) {
      const error = (data as { error?: { code?: string; message?: string; field?: string } })?.error;
      throw new ApiError(sentence(error?.message) ?? UNEXPECTED, false, error?.code, error?.field);
    }
    return data as T;
  }

  const me = () => request<Me>("GET", "me");
  // The token is asked for each time: a page may be open for days.
  const change = async <T>(method: string, path: string, body?: unknown) => request<T>(method, path, body, (await me()).csrf);
  const one = (name: string) => `workspaces/${encodeURIComponent(name)}`;
  const account = (id: string) => `accounts/${encodeURIComponent(id)}`;

  return {
    me,
    options: () => request<Options>("GET", "options"),
    workspaces: async () => (await request<{ workspaces: Workspace[] }>("GET", "workspaces")).workspaces,
    // With the address of the sandboxes' host, which the second interface is told (ADR 0040).
    listed: () => request<{ workspaces: Workspace[]; boxes?: string }>("GET", "workspaces"),
    create: (w: NewWorkspace) => change<Workspace>("POST", "workspaces", w),
    patch: (name: string, c: Change) => change<Workspace>("PATCH", one(name), c),
    remove: (name: string) => change<{ volume: string }>("DELETE", one(name)),
    projects: (name: string) => request<Projects>("GET", `${one(name)}/projects`),
    addProject: (name: string, p: NewProject & ProjectAccess & { powerState?: "On" }) => change<Project>("POST", `${one(name)}/projects`, p),
    retryProject: (name: string, id: string, p: ProjectAccess & { kind?: "existing" }) =>
      change<Project>("POST", `${one(name)}/projects/${encodeURIComponent(id)}/retry`, p),
    forgetProject: (name: string, id: string) => change<unknown>("DELETE", `${one(name)}/projects/${encodeURIComponent(id)}`),
    checkGit: (url: string) => change<GitCheck>("POST", "git/check", { url }),
    disks: async () => (await request<{ disks: Disk[] }>("GET", "disks")).disks,
    deleteDisk: (name: string) => change<unknown>("DELETE", `disks/${encodeURIComponent(name)}`),
    accounts: () => request<Accounts>("GET", "accounts"),
    testAccount: (of: { provider: string; key: string } | { id: string }) => change<TestResult>("POST", "accounts/test", of),
    addAccount: (account: { provider: string; key: string; label: string }) => change<Account>("POST", "accounts", account),
    changeAccount: (id: string, c: { label?: string; models?: string[]; harnesses?: string[] }) => change<Account>("PATCH", account(id), c),
    replaceKey: (id: string, key: string) => change<Account>("PUT", `${account(id)}/key`, { key }),
    deleteAccount: (id: string) => change<unknown>("DELETE", account(id)),
    // A new account on a Git server: "github", or "git" for the others.
    addGitAccount: (of: { provider: "github"; key: string } | { provider: "git"; server: string; key: string; username?: string }) =>
      change<GitAccount>("POST", "accounts", of),
    searchRepositories: (query: string) =>
      request<{ repositories: FoundRepository[]; problems: SearchProblem[] }>("GET", `accounts/git/repositories?query=${encodeURIComponent(query)}`),
    startSignIn: (of: SignInFor) => change<SignInState>("POST", "accounts/sign-in", of),
    signInState: (id: string) => change<SignInState>("POST", "accounts/sign-in/state", { id }),
    signInCode: (id: string, code: string) => change<SignInState>("POST", "accounts/sign-in/code", { id, code }),
    cancelSignIn: (id: string) => change<SignInState>("POST", "accounts/sign-in/cancel", { id }),
    setup: () => request<Setup>("GET", "setup"),
    putSetupFile: (f: PutSetupFile) => change<SetupSaved>("PUT", "setup/file", f),
    deleteSetupFile: (path: string, version: string) =>
      change<SetupSaved>("DELETE", `setup/file?path=${encodeURIComponent(path)}&version=${encodeURIComponent(version)}`),
    // "" removes it.
    putSetupScript: (content: string, version?: string) => change<SetupSaved>("PUT", "setup/script", { content, ...(version ? { version } : {}) }),
    sandboxSetup: (name: string) => request<SandboxSetup>("GET", `${one(name)}/setup`),
    runSetup: (name: string, version: string) => change<SandboxSetup>("POST", `${one(name)}/setup/run`, { version }),
    replaceInSandbox: (name: string, path: string, seen: string) => change<SandboxSetup>("POST", `${one(name)}/setup/replace`, { path, seen }),
  };
}

export type Api = ReturnType<typeof createApi>;

// The gateway's messages start in lower case and end without a full stop.
function sentence(message: string | undefined): string | undefined {
  if (!message) return undefined;
  return message.charAt(0).toUpperCase() + message.slice(1) + (/[.!?]$/.test(message) ? "" : ".");
}
