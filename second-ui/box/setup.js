// The owner's accounts as provider instances of the second interface's server, written into its
// settings file, which it watches (A3, A9), with only each account's models (A7).
// With --follow it reads the list every second: in gVisor no event tells of a change from outside.
// Ours are the keys that begin with "kaw-"; the rest is the user's.
"use strict";
const crypto = require("crypto");
const fs = require("fs");
const path = require("path");

const { HOME, T3CODE_HOME, KAW_ACCOUNTS, KAW_ACCOUNTS_FILE, LITELLM_BASE_URL: baseURL } = process.env;
const base = T3CODE_HOME || path.join(HOME, ".t3");
const file = path.join(base, "userdata/settings.json");
const accountsFile = KAW_ACCOUNTS_FILE || "/etc/kaw/accounts/accounts.json";
// The server adds its own list of models to every instance: what an account lacks is hidden.
const known = Object.fromEntries(
  Object.entries(require("./model-manifest.json").providers).map(([driver, p]) => [driver, p.models.map((m) => m.slug)]),
);
const effortLabels = { low: "Low", medium: "Medium", high: "High", xhigh: "Extra High", max: "Max" };

const read = (f) => (fs.existsSync(f) ? fs.readFileSync(f, "utf8") : undefined);
// Without the file, what the controller passed at the start.
const list = () => (baseURL && (read(accountsFile) ?? KAW_ACCOUNTS)) || "[]";

// The catalog of an account's models that litellm-setup.js writes, at the start and when the list
// changes (accounts-live.js). Codex reads it only when its instance changes, which names what is
// in it. OpenCode reads its file itself, and its instance stays as it is: a change of an instance
// ends its running answers.
const catalog = (a) => path.join(HOME, `.kaw/codex-models-${a.id}.json`);
const mark = (file) => crypto.createHash("sha256").update(read(file) ?? "").digest("hex").slice(0, 16);
// An account's instance has a colour, so that the picker shows whose it is even where it is the
// only one of its agent.
const colour = "#64748b";

// The models the server last found for an instance, and when it last failed to find any.
function found(id) {
  try {
    const c = JSON.parse(read(path.join(base, `caches/${id}.json`)));
    return { models: c.models.map((m) => m.slug), failed: c.status === "error" && !c.models.length ? c.checkedAt : undefined };
  } catch {
    return { models: [] };
  }
}
// omp and OpenCode also offer whatever else they come across, such as a cloud's models on a machine
// of that cloud: all but the accounts' is hidden (A7).
const only = (own, ...others) => ({ hiddenModels: [...new Set(others.flat())].filter((m) => !own.includes(m)), modelOrder: own });

// omp asks for its models only when an instance starts: one per account, so that a change of one
// ends no other's answers. Each gets every provider of the file and hides the others'.
const ompFile = () => JSON.parse(read(path.join(HOME, ".kaw/omp.json")) ?? "{}");
const ompMark = (a, providers) => crypto.createHash("sha256").update(JSON.stringify(providers[`kaw-${a.id}`] ?? "")).digest("hex").slice(0, 16);

const env = (values) => Object.entries(values).map(([name, value]) => ({ name, value, sensitive: false }));

// Models the server doesn't know, with the levels of thought of the account's list.
const custom = (driver, models) =>
  models
    .filter((m) => !known[driver].includes(m.name))
    .map((m) => ({
      slug: m.name,
      name: m.label ?? m.name,
      ...(m.efforts?.length && {
        capabilities: {
          optionDescriptors: [
            {
              id: "effort",
              label: "Effort",
              type: "select",
              options: m.efforts.map((id) => ({ id, label: effortLabels[id] ?? id, ...(id === m.defaultEffort && { isDefault: true }) })),
            },
          ],
        },
      }),
    }));

// As litellm-setup.js sets Claude Code up for Paseo.
function claude(a) {
  const role = (kind) => (a.models.find((m) => m.name.includes(kind)) ?? a.models[0]).name;
  const foreign = a.models.every((m) => !m.name.startsWith("claude-"));
  return {
    driver: "claudeAgent",
    displayName: `Claude · ${a.label}`,
    accentColor: colour,
    environment: env({
      ANTHROPIC_BASE_URL: baseURL.replace(/\/v1$/, ""),
      ANTHROPIC_AUTH_TOKEN: a.key,
      // Not beside the token.
      ANTHROPIC_API_KEY: "",
      CLAUDE_CODE_OAUTH_TOKEN: "",
      // The account's address and key, not those in the user's settings files
      // (image/litellm-setup.js).
      CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST: "1",
      // Side tasks and subagents would ask for models the key may not use.
      ANTHROPIC_SMALL_FAST_MODEL: role("haiku"),
      ANTHROPIC_DEFAULT_HAIKU_MODEL: role("haiku"),
      ANTHROPIC_DEFAULT_SONNET_MODEL: role("sonnet"),
      ANTHROPIC_DEFAULT_OPUS_MODEL: role("opus"),
      ...(foreign && {
        CLAUDE_CODE_MAX_CONTEXT_TOKENS: String(Math.min(...a.models.map((m) => m.contextWindow))),
        CLAUDE_CODE_MAX_OUTPUT_TOKENS: String(Math.min(...a.models.map((m) => m.maxOutputTokens))),
      }),
      CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC: "1",
      ...(!a.atAnthropic && { CLAUDE_CODE_AUTO_MODE_SERVER: "0" }),
    }),
    config: {
      binaryPath: "/usr/local/bin/claude",
      customModels: custom("claudeAgent", a.models),
      ...(!a.atAnthropic && { launchArgs: "--disallowedTools WebSearch" }),
    },
  };
}

// The accounts share Codex's home, so that a chat can change between them. Their keys are in a
// variable; accounts with a ChatGPT sign-in made inside a sandbox would need a home of their own
// again.
function codex(a) {
  const args = {
    model_provider: "kaw",
    "model_providers.kaw.name": "kaw",
    "model_providers.kaw.base_url": baseURL,
    "model_providers.kaw.env_key": "OPENAI_API_KEY",
    "model_providers.kaw.wire_api": "responses",
    ...(fs.existsSync(catalog(a)) && { model_catalog_json: catalog(a) }),
    web_search: "disabled",
  };
  return {
    driver: "codex",
    displayName: `Codex · ${a.label}`,
    accentColor: colour,
    environment: env({ OPENAI_API_KEY: a.key, KAW_CATALOG: mark(catalog(a)) }),
    config: {
      binaryPath: "/usr/local/bin/codex",
      homePath: "~/.codex",
      launchArgs: Object.entries(args).map(([k, v]) => `-c ${k}=${v}`).join(" "),
      customModels: custom("codex", a.models),
    },
  };
}

// Also returns which instances' lists are cut down to "own".
function ours(accounts) {
  const instances = {};
  const models = {};
  const harness = { claude: ["claudeAgent", claude], codex: ["codex", codex] };
  for (const a of accounts) {
    if (!a.models?.length) continue;
    for (const [name, [driver, make]] of Object.entries(harness)) {
      if (!a.harnesses.includes(name)) continue;
      const id = `kaw-${name}-${a.id}`;
      const names = a.models.map((m) => m.name);
      instances[id] = make(a);
      models[id] = { hiddenModels: known[driver].filter((m) => !names.includes(m)), modelOrder: names };
    }
  }
  // One for all: the accounts are its providers, in the file litellm-setup.js writes.
  const shared = accounts.filter((a) => a.harnesses.includes("opencode"));
  if (shared.length) {
    const own = shared.flatMap((a) => (a.models ?? []).map((m) => `kaw-${a.id}/${m.name}`));
    const listed = found("kaw-opencode").models;
    // The administrator's too.
    models["kaw-opencode"] = only([...own, ...listed.filter((m) => m.startsWith("litellm/"))], listed);
    instances["kaw-opencode"] = {
      driver: "opencode",
      displayName: "OpenCode",
      // Without the models OpenCode offers by itself, which aren't the account's.
      environment: env({ OPENCODE_CONFIG_CONTENT: JSON.stringify({ disabled_providers: ["opencode"] }) }),
      config: { binaryPath: "/usr/local/bin/opencode" },
    };
  }
  const providers = ompFile();
  for (const a of accounts) {
    if (!a.models?.length || !a.harnesses.includes("omp")) continue;
    const id = `kaw-omp-${a.id}`;
    instances[id] = {
      driver: "acpRegistry",
      displayName: `omp · ${a.label}`,
      accentColor: colour,
      // On a machine of Amazon's omp would take its cloud's models for usable.
      environment: env({ KAW_CATALOG: ompMark(a, providers), AWS_EC2_METADATA_DISABLED: "true" }),
      config: {
        source: "local",
        commandPath: "/opt/harness/bin/omp",
        commandArgs: ["acp"],
        customModels: a.models.map((m) => ({ slug: `kaw-${a.id}/${m.name}`, name: m.label ?? m.name })),
      },
    };
    const own = a.models.map((m) => `kaw-${a.id}/${m.name}`);
    const all = Object.entries(providers).flatMap(([name, p]) => p.models.map((m) => `${name}/${m.id}`));
    // "default" stands for them until omp has answered.
    models[id] = only(own, all, found(id).models, "default");
  }
  return { instances, models };
}

// As the server reads its file: with a byte order mark, comments and trailing commas.
function lenient(text) {
  const plain = text
    .replace(/^\uFEFF/, "")
    .replace(/("(?:[^"\\]|\\.)*")|\/\/[^\r\n]*|\/\*[\s\S]*?\*\//g, (all, string) => string ?? " ")
    .replace(/("(?:[^"\\]|\\.)*")|([[{]\s*,)|,(\s*[}\]])/g, (all, string, empty, end) => string ?? empty ?? end);
  return JSON.parse(plain);
}

// A settings file the server can't read is put aside at the start, and a new one begins: without
// that the accounts would never get into it.
function putAsideUnreadable() {
  try {
    const settings = lenient(fs.readFileSync(file, "utf8"));
    if (settings && typeof settings === "object" && !Array.isArray(settings)) return;
  } catch (error) {
    if (error.code === "ENOENT") return;
  }
  const aside = `${file}.unreadable-${new Date().toISOString().replace(/[:.]/g, "-")}`;
  fs.renameSync(file, aside);
  console.log(`second-ui: settings.json can't be read: it is now ${aside}, and a new one is begun`);
}

// Older images gave each Codex account a folder of links to ~/.codex, into which Codex wrote files
// of its own, and then refused to start. Such a folder goes if it holds nothing else.
const codexWrites = /^(installation_id|\.sandbox_migration|session_index\.jsonl(\.lock)?)$/;
// Codex's trust of a project, which it writes by itself.
const trustOnly = (text) => text.split("\n").every((line) => /^(\[projects\..*\]|trust_level = "\w+")?$/.test(line));
const nothingOfTheUsers = (dir) =>
  fs.readdirSync(dir, { withFileTypes: true }).every((e) => {
    const at = path.join(dir, e.name);
    if (e.isSymbolicLink() || codexWrites.test(e.name) || e.name === "tmp" || e.name === ".tmp") return true;
    if (e.isDirectory()) return nothingOfTheUsers(at);
    return e.name === "config.toml" && trustOnly(fs.readFileSync(at, "utf8"));
  });
function removeOldCodexHomes() {
  const homes = path.join(HOME, ".kaw/second-ui");
  if (!fs.existsSync(homes)) return;
  for (const name of fs.readdirSync(homes)) {
    const dir = path.join(homes, name);
    try {
      // Removing takes the links, not what they lead to.
      if (name.startsWith("codex-") && fs.lstatSync(dir).isDirectory() && nothingOfTheUsers(dir)) fs.rmSync(dir, { recursive: true });
    } catch (error) {
      console.error(`second-ui: ${dir} was left: ${error.message}`);
    }
  }
}

const notOurs = (map) => Object.fromEntries(Object.entries(map ?? {}).filter(([id]) => !id.startsWith("kaw-")));

// Writes the settings for these accounts and returns the keys that are ours there.
function apply(accounts) {
  const before = read(file);
  const settings = before === undefined ? {} : JSON.parse(before);
  const { instances, models } = ours(accounts);
  const old = settings.providerInstances ?? {};
  for (const [id, instance] of Object.entries(instances)) {
    // Whether it shows, and in which colour, is the user's to say.
    instance.enabled = old[id]?.enabled ?? true;
    if (old[id]?.accentColor) instance.accentColor = old[id].accentColor;
    // An OpenCode that started too slowly offers nothing until the server looks again, minutes
    // later. A changed instance is looked at at once, and one without models has no answer to
    // end. At most once a minute.
    if (id !== "kaw-opencode") continue;
    const last = old[id]?.environment?.find((e) => e.name === "KAW_RETRY")?.value;
    const { failed } = found(id);
    const retry = failed && !(Date.parse(failed) - Date.parse(last) < 60000) ? failed : last;
    if (retry) instance.environment = [...instance.environment, ...env({ KAW_RETRY: retry })];
  }
  settings.providerInstances = { ...notOurs(old), ...instances };
  // The server's own instances use a sign-in made inside the sandbox, of which there is none:
  // off until the user turns them on. The one exception to "our keys only".
  for (const driver of ["claudeAgent", "codex", "opencode"]) settings.providerInstances[driver] ??= { driver, enabled: false };
  settings.providerModelPreferences = { ...notOurs(settings.providerModelPreferences), ...models };

  const after = JSON.stringify(settings, null, 2) + "\n";
  if (after !== before) {
    fs.mkdirSync(path.dirname(file), { recursive: true });
    // Renamed into place: a full disk must not leave half a file.
    fs.writeFileSync(`${file}.kaw`, after, { mode: 0o600 });
    fs.renameSync(`${file}.kaw`, file);
  }
  return Object.keys(instances);
}

// The server writes the file too: it is only written again when the list or a catalog changed, or
// when it lacks what we put there. And only once they have stayed so for a few rounds: a change
// of the list comes before that of the catalogs, and a second change of an instance right after
// a first one reaches OpenCode's list only much later.
let applied;
let next;
let quiet = 0;
let ids = [];
function step(atOnce) {
  const listed = list();
  const accounts = JSON.parse(listed);
  const providers = ompFile();
  const state = [
    listed,
    ...accounts.map((a) => mark(catalog(a)) + ompMark(a, providers)),
    ...ids.map((id) => JSON.stringify(found(id))),
  ].join("\n");
  if (state === applied) {
    const has = JSON.parse(read(file) ?? "{}").providerInstances ?? {};
    if (ids.every((id) => id in has)) return;
  }
  quiet = state === next ? quiet + 1 : 0;
  next = state;
  if (!atOnce && quiet < 3) return;
  ids = apply(accounts);
  applied = state;
}

if (process.argv.includes("--follow")) {
  // In this process, as another one would take memory.
  require("./same-projects.js").follow();
  setInterval(() => {
    try {
      step(false);
    } catch (error) {
      console.error(`the accounts were not brought up to date: ${error.message}`);
    }
  }, 1000);
} else {
  removeOldCodexHomes();
  putAsideUnreadable();
  step(true);
}
