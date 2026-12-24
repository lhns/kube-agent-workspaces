// Signing in to a provider: the vendor's own command runs unchanged in a terminal nobody sees,
// and a dialog shows what it prints. No React and no imports, so that node can test it.

export const accounts = [
  { id: "claude", name: "Claude", label: "Claude", command: "claude auth login", status: "claude auth status", seconds: 900 },
  { id: "codex", name: "Codex", label: "Codex (ChatGPT)", command: "codex login --device-auth", status: "codex login status", seconds: 900 },
  // The workspace image's command, which also clones the repository afterwards: hence the time.
  { id: "github", name: "GitHub", label: "GitHub", command: "kaw-github-login", status: "gh auth status --hostname github.com", seconds: 1800 },
] as const;

export type Account = (typeof accounts)[number];

// What the user agrees to by signing in, in the sandbox of that name.
export function signInWarning(account: Account, place: string): string {
  if (account.id === "github") return `An agent in ${place} can then read and change every repository this sign-in covers.`;
  return `Your ${account.label} account is used only in ${place}, an agent working in it could read the login, and a subscription is not counted under model costs.`;
}

export function terminalName(account: Account): string {
  return `paseo-sign-in-${account.id}`;
}

// Wide, so that a link isn't wrapped: what is read back keeps the terminal's lines.
export const size = { rows: 50, cols: 1000 };

// What the terminal runs. The last line says how the command ended and whether the account is
// signed in now; the wait after it lets the dialog read that, and ends the terminal if nobody does.
export function signInScript(account: Account): string {
  return `trap : INT
printf '\\033]0;Sign in to ${account.name}\\007'
timeout --foreground ${account.seconds} ${account.command}
code=$?
${account.status} >/dev/null 2>&1
status=$?
printf '\\nThis terminal closes in 2 minutes.\\n[sign-in exit=%s status=%s]\\n' "$code" "$status"
sleep 120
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
