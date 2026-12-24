// Signing in to a provider: the vendor's own command runs unchanged in a terminal nobody sees,
// and a dialog shows what it prints. No React and no imports, so that node can test it.

export const accounts = [
  { id: "claude", name: "Claude", label: "Claude", command: "claude auth login", status: "claude auth status", seconds: 900 },
  { id: "codex", name: "Codex", label: "Codex (ChatGPT)", command: "codex login --device-auth", status: "codex login status", seconds: 900 },
  // The workspace image's command, which also clones the repository afterwards: hence the time.
  { id: "github", name: "GitHub", label: "GitHub", command: "kaw-github-login", status: "gh auth status --hostname github.com", seconds: 1800 },
] as const;

export type Account = (typeof accounts)[number];

// What the user agrees to by signing in, in the sandbox of that name. `costs`: whether model
// costs are tracked, which a subscription's are not.
export function signInWarning(account: Account, place: string, costs: boolean): string {
  if (account.id === "github") return `An agent in ${place} can then read and change every repository this sign-in covers.`;
  const stored = `Your ${account.label} login is stored in ${place}`;
  return costs ? `${stored}, and agents in it could read it. A subscription isn't counted under model costs.` : `${stored}. Agents in it could read it.`;
}

export function terminalName(account: Account): string {
  return `paseo-sign-in-${account.id}`;
}

// Wide, so that a link isn't wrapped: what is read back keeps the terminal's lines.
export const size = { rows: 50, cols: 1000 };

// What the terminal runs. The last line says how the command ended and whether the account is
// signed in now. The wait after it lets the dialog read that, also by someone who comes back later,
// and ends the terminal if nobody does.
export function signInScript(account: Account): string {
  return `trap : INT
printf '\\033]0;Sign in to ${account.name}\\007'
timeout --foreground ${account.seconds} ${account.command}
code=$?
${account.status} >/dev/null 2>&1
status=$?
printf '\\nThis terminal closes in an hour.\\n[sign-in exit=%s status=%s]\\n' "$code" "$status"
sleep 3600
`;
}

// The only places a sign-in may send the user. What the sandbox prints is not trusted: it only
// chooses what the dialog shows.
const links: Record<Account["id"], { hosts: string[]; paths: string[] }> = {
  claude: { hosts: ["claude.ai", "claude.com", "platform.claude.com"], paths: ["/oauth/authorize", "/cai/oauth/authorize"] },
  codex: { hosts: ["auth.openai.com"], paths: ["/codex/device"] },
  github: { hosts: ["github.com"], paths: ["/login/device"] },
};

export function allowedLink(text: string, account: Account): string | undefined {
  let url: URL;
  try {
    url = new URL(text);
  } catch {
    return undefined;
  }
  const { hosts, paths } = links[account.id];
  const ok = url.protocol === "https:" && !url.username && !url.password && !url.port && hosts.includes(url.hostname) && paths.includes(url.pathname);
  return ok ? url.href : undefined;
}

export interface SignIn {
  link?: string;
  // The one-time code to enter on the vendor's page. Claude gives one to paste back instead.
  code?: string;
  cloning: boolean;
  end?: { exit: number; status: number };
}

export function readSignIn(lines: readonly string[], account: Account): SignIn {
  let link: string | undefined;
  const codes = new Set<string>();
  let end: SignIn["end"];
  for (const line of lines) {
    // A line that fills the terminal may have cut its link off.
    if (line.length < size.cols) link ??= line.match(/https:\/\/[^\s"'<>]+/g)?.map((text) => allowedLink(text, account)).find(Boolean);
    if (account.id !== "claude") for (const code of line.match(/\b[A-Z0-9]{4}-[A-Z0-9]{4,5}\b/g) ?? []) codes.add(code);
    const marker = /^\[sign-in exit=(\d+) status=(\d+)\]$/.exec(line.trim());
    if (marker) end = { exit: Number(marker[1]), status: Number(marker[2]) };
  }
  const [code] = codes;
  return {
    ...(link ? { link } : {}),
    // Two different ones: no telling which is meant.
    ...(codes.size === 1 && code ? { code } : {}),
    cloning: lines.some((line) => line.startsWith("Cloning ")),
    ...(end ? { end } : {}),
  };
}

// Whether the sign-in that ended worked. The status alone only says the account is signed in,
// maybe from before. GitHub's command goes on to copy the repository in, which may fail after it.
export function succeeded({ end, cloning }: SignIn, account: Account): boolean {
  return end?.status === 0 && (end.exit === 0 || (account.id === "github" && cloning));
}

// The terminal this browser started for an account of a sandbox. Only that one is taken up again:
// anything in the sandbox can make a terminal of the same name, with a code of its own.
export interface Started {
  workspaceId: string;
  id: string;
}

export type Store = { getItem(key: string): string | null; setItem(key: string, value: string): void };

const startedKey = (serverId: string, account: Account) => `kaw-signin ${serverId} ${account.id}`;

export function started(store: Store | undefined, serverId: string, account: Account): Started | undefined {
  try {
    const value = JSON.parse(store?.getItem(startedKey(serverId, account)) || "null");
    return typeof value?.workspaceId === "string" && typeof value.id === "string" ? value : undefined;
  } catch {
    return undefined;
  }
}

export function remember(store: Store | undefined, serverId: string, account: Account, terminal: Started | undefined): void {
  try {
    store?.setItem(startedKey(serverId, account), terminal ? JSON.stringify({ workspaceId: terminal.workspaceId, id: terminal.id }) : "");
  } catch {
    // A full or closed store only costs taking it up again.
  }
}

// Which of a sandbox's terminals is the one started, and which others of the account's sign-in are
// left over.
export function signInTerminals(entries: readonly { id: string; name: string }[], account: Account, mine: Started | undefined) {
  const ofAccount = entries.filter((terminal) => terminal.name === terminalName(account)).map((terminal) => terminal.id);
  return { found: ofAccount.find((id) => id === mine?.id), leftover: ofAccount.filter((id) => id !== mine?.id) };
}

const said = (lines: readonly string[]) => lines.filter((line) => line.trim() !== "");

export function lineCount(lines: readonly string[]): number {
  return said(lines).length;
}

// Whether, since a code was typed at `count` lines, the command asks for it again: a new line that
// ends in a prompt.
export function asksAgain(lines: readonly string[], count: number): boolean {
  const all = said(lines);
  return all.length > count && all[all.length - 1]!.trimEnd().endsWith(">");
}

// A pasted code is typed into the terminal, so only one line of visible characters goes there.
export function pastedCode(input: string): string | undefined {
  const code = input.trim();
  return /^[\x21-\x7e]{1,2048}$/.test(code) ? code : undefined;
}
