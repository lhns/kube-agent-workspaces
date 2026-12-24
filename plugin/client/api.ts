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
  powerState: "On" | "Off";
  phase: Phase;
  message: string;
  serverID: string;
  createdAt: string;
  // The last start could not clone the repository.
  repositoryMissing?: boolean;
  cost?: Cost;
}

// A disk kept from a deleted workspace, under that workspace's name.
export interface Disk {
  name: string;
  storage: string;
  createdAt: string;
  repository?: { url: string; ref?: string };
}

export interface Options {
  profiles: { name: string; storage: string }[];
  grants: { name: string; hosts: string[] }[];
  // A gateway from before doesn't say.
  maxNameLength?: number;
}

export interface NewWorkspace {
  name: string;
  repository?: { url: string; ref?: string };
  profile?: string;
  storage?: string;
  grants?: string[];
  // Takes over the kept disk of this name, with its repository.
  restore?: boolean;
}

export interface Change {
  powerState?: "On" | "Off";
  storage?: string;
  grants?: string[];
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
  constructor(message: string, signedOut = false) {
    super(message);
    this.signedOut = signedOut;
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
    if (!ok) throw new ApiError(sentence((data as { error?: { message?: string } })?.error?.message) ?? UNEXPECTED);
    return data as T;
  }

  const me = () => request<Me>("GET", "me");
  // The token is asked for each time: a page may be open for days.
  const change = async <T>(method: string, path: string, body?: unknown) => request<T>(method, path, body, (await me()).csrf);
  const one = (name: string) => `workspaces/${encodeURIComponent(name)}`;

  return {
    me,
    options: () => request<Options>("GET", "options"),
    workspaces: async () => (await request<{ workspaces: Workspace[] }>("GET", "workspaces")).workspaces,
    create: (w: NewWorkspace) => change<Workspace>("POST", "workspaces", w),
    patch: (name: string, c: Change) => change<Workspace>("PATCH", one(name), c),
    remove: (name: string) => change<{ volume: string }>("DELETE", one(name)),
    disks: async () => (await request<{ disks: Disk[] }>("GET", "disks")).disks,
    deleteDisk: (name: string) => change<unknown>("DELETE", `disks/${encodeURIComponent(name)}`),
  };
}

export type Api = ReturnType<typeof createApi>;

// The gateway's messages start in lower case and end without a full stop.
function sentence(message: string | undefined): string | undefined {
  if (!message) return undefined;
  return message.charAt(0).toUpperCase() + message.slice(1) + (/[.!?]$/.test(message) ? "" : ".");
}
