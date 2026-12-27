// Ours: the platform's user API (docs/user-api.md), as far as this app uses it.
export interface Sandbox {
  readonly name: string;
  readonly phase: "Off" | "Starting" | "Running" | "Stopping" | "Error";
  readonly powerState: "On" | "Off";
  readonly message: string;
  readonly serverID: string;
  readonly waitsForRoom?: boolean;
}

export interface Listed {
  // The address of the sandboxes' host, under which each has its own path.
  readonly boxes: string;
  readonly workspaces: ReadonlyArray<Sandbox>;
}

const API = "/.kaw/api/v1/";

async function call<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(API + path, init);
  const body = await res.json().catch(() => null);
  if (!res.ok) throw new Error(body?.error?.message ?? `the platform answered ${res.status}`);
  return body as T;
}

export const list = () => call<Listed>("workspaces");

export async function setPower(name: string, powerState: Sandbox["powerState"]) {
  const { csrf } = await call<{ csrf: string }>("me");
  await call(`workspaces/${encodeURIComponent(name)}`, {
    method: "PATCH",
    headers: { "content-type": "application/json", "x-kaw-csrf": csrf },
    body: JSON.stringify({ powerState }),
  });
}

// The sandboxes whose interface has answered, by server ID.
export const answering = new Set<string>();
