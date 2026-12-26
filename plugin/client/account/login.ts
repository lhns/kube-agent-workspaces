// Whether a sandbox has a sign-in of its own for Claude Code and Codex, and what a failed turn
// says about it. No React, so that node can test it.

export type Login = "in" | "out" | "unknown";

// The agents that sign in inside a sandbox, and by what the user knows the account as.
export const services = { claude: "Claude", codex: "ChatGPT" } as const;
export type OwnAgent = keyof typeof services;
export const hasOwnLogin = (agent: string): agent is OwnAgent => Object.hasOwn(services, agent);

// Paseo's diagnostic of Claude Code holds what `claude auth status` says, which also covers a key
// the sandbox got in its environment.
export function claudeLogin(diagnostic: string): Login {
  const found = /"loggedIn":\s*(true|false)/.exec(diagnostic);
  if (!found) return "unknown";
  return found[1] === "true" ? "in" : "out";
}

export interface Entry {
  name: string;
  modifiedAt: string;
}

// Where each keeps its login, under the home directory. Only the names and times are looked at.
export const credentials: Record<OwnAgent, { directory: string; file: string }> = {
  claude: { directory: ".claude", file: ".credentials.json" },
  codex: { directory: ".codex", file: "auth.json" },
};

export interface Found {
  login: Login;
  // When the stored login was last written.
  changed?: number;
}

// `entries` is null where there is no such directory.
export function codexFound(entries: readonly Entry[] | null): Found {
  const file = entries?.find((entry) => entry.name === credentials.codex.file);
  return file ? { login: "in", changed: Date.parse(file.modifiedAt) } : { login: "out" };
}

// A turn that failed for want of a sign-in outranks what is stored: the vendors' status commands
// call an expired login signed in. Until a newer one is written.
export function loginAfter(found: Found | undefined, failedAt: number | undefined): Login {
  if (!found) return failedAt === undefined ? "unknown" : "out";
  if (failedAt !== undefined && !(found.changed !== undefined && found.changed > failedAt)) return "out";
  return found.login;
}

// The text of a failed turn, as Paseo stores it in the chat.
export const errorPrefix = "[System Error] ";

// Whether it failed because nobody is signed in, or the vendor refused who is.
export function isAuthError(agent: OwnAgent, error: string): boolean {
  if (!error.startsWith(errorPrefix)) return false;
  if (agent === "claude") return /^code: authentication_failed$/m.test(error);
  // Codex gives a refused request the code of a lost connection; its words tell them apart.
  return /^code: unauthorized$/m.test(error) || /unexpected status 401 Unauthorized|Not logged in/.test(error);
}
