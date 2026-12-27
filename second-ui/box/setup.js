// The owner's accounts as provider instances of the second interface's server, written into its
// settings file, which it watches (A3, A9), with only each account's models (A7).
// With --follow it reads the list every 2 s: in gVisor no event tells of a change from outside.
// Ours are the keys that begin with "kaw-"; the rest is the user's.
"use strict";
const fs = require("fs");
const path = require("path");

const { HOME, T3CODE_HOME, KAW_ACCOUNTS, KAW_ACCOUNTS_FILE, LITELLM_BASE_URL: baseURL } = process.env;
const file = path.join(T3CODE_HOME || path.join(HOME, ".t3"), "userdata/settings.json");
const accountsFile = KAW_ACCOUNTS_FILE || "/etc/kaw/accounts/accounts.json";
// The server adds its own list of models to every instance: what an account lacks is hidden.
const known = Object.fromEntries(
  Object.entries(require("./model-manifest.json").providers).map(([driver, p]) => [driver, p.models.map((m) => m.slug)]),
);
const effortLabels = { low: "Low", medium: "Medium", high: "High", xhigh: "Extra High", max: "Max" };

const read = (f) => (fs.existsSync(f) ? fs.readFileSync(f, "utf8") : undefined);
// Without the file, what the controller passed at the start.
const list = () => (baseURL && (read(accountsFile) ?? KAW_ACCOUNTS)) || "[]";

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
    environment: env({
      ANTHROPIC_BASE_URL: baseURL.replace(/\/v1$/, ""),
      ANTHROPIC_AUTH_TOKEN: a.key,
      // Not beside the token.
      ANTHROPIC_API_KEY: "",
      CLAUDE_CODE_OAUTH_TOKEN: "",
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

// The accounts share Codex's home, so that a chat can change between them; each has its own
// sign-in folder. The catalog of an account's models is litellm-setup.js's.
function codex(a) {
  const catalog = path.join(HOME, `.kaw/codex-models-${a.id}.json`);
  const args = {
    model_provider: "kaw",
    "model_providers.kaw.name": "kaw",
    "model_providers.kaw.base_url": baseURL,
    "model_providers.kaw.env_key": "OPENAI_API_KEY",
    "model_providers.kaw.wire_api": "responses",
    ...(fs.existsSync(catalog) && { model_catalog_json: catalog }),
    web_search: "disabled",
  };
  return {
    driver: "codex",
    displayName: `Codex · ${a.label}`,
    environment: env({ OPENAI_API_KEY: a.key }),
    config: {
      binaryPath: "/usr/local/bin/codex",
      homePath: "~/.codex",
      shadowHomePath: `~/.kaw/second-ui/codex-${a.id}`,
      launchArgs: Object.entries(args).map(([k, v]) => `-c ${k}=${v}`).join(" "),
      customModels: custom("codex", a.models),
    },
  };
}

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
  // One of each: the accounts are their providers, in the files litellm-setup.js writes.
  if (accounts.some((a) => a.harnesses.includes("opencode")))
    instances["kaw-opencode"] = {
      driver: "opencode",
      displayName: "OpenCode",
      // Without the models OpenCode offers by itself, which aren't the account's.
      environment: env({ OPENCODE_CONFIG_CONTENT: JSON.stringify({ disabled_providers: ["opencode"] }) }),
      config: { binaryPath: "/usr/local/bin/opencode" },
    };
  if (accounts.some((a) => a.harnesses.includes("omp")))
    instances["kaw-omp"] = {
      driver: "acpRegistry",
      displayName: "omp",
      config: { source: "local", commandPath: "/opt/harness/bin/omp", commandArgs: ["acp"] },
    };
  return { instances, models };
}

const notOurs = (map) => Object.fromEntries(Object.entries(map ?? {}).filter(([id]) => !id.startsWith("kaw-")));

// Writes the settings for these accounts and returns the keys that are ours there.
function apply(accounts) {
  const before = read(file);
  const settings = before === undefined ? {} : JSON.parse(before);
  const { instances, models } = ours(accounts);
  const old = settings.providerInstances ?? {};
  for (const [id, instance] of Object.entries(instances)) {
    // Whether it shows is the user's to say.
    instance.enabled = old[id]?.enabled ?? true;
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

// The server writes the file too: it is only written again when the list changed, or when it
// lacks what we put there.
let applied;
let ids = [];
function step() {
  const listed = list();
  if (listed === applied) {
    const has = JSON.parse(read(file) ?? "{}").providerInstances ?? {};
    if (ids.every((id) => id in has)) return;
  }
  ids = apply(JSON.parse(listed));
  applied = listed;
}

if (process.argv.includes("--follow")) {
  setInterval(() => {
    try {
      step();
    } catch (error) {
      console.error(`the accounts were not brought up to date: ${error.message}`);
    }
  }, 2000);
} else {
  step();
}
