// The image's files in the home directory, written at every start, and when the owner's accounts
// change while the sandbox runs (accounts-live.js), so that both give the same: the provider
// "LiteLLM" for OpenCode and omp out of what the controller passes, since the models change, and
// omp's notes about the sandbox. They are ours alone; the user's configuration is not touched.
// Without LiteLLM the provider's files are removed.
// A model the administrator offers in Claude Code or Codex also gets an entry of its own in
// Paseo's config.json, "kaw-...". The harness's own entry, with the user's sign-in, stays.
// So does each of the owner's accounts: an entry per account for Claude Code and Codex, and a
// provider for OpenCode and omp, named so that two accounts can be told apart. Their ids come
// from the account's, so that a new name moves no chat.
const fs = require("fs");
const os = require("os");
const path = require("path");
const { execFileSync } = require("child_process");

const { HOME, PASEO_HOME, LITELLM_BASE_URL: baseURL, LITELLM_API_KEY: key, KAW_LLM_MODELS, KAW_ACCOUNTS, PI_CODING_AGENT_DIR } = process.env;

function put(file, content) {
  if (content === undefined) return fs.rmSync(file, { force: true });
  fs.mkdirSync(path.dirname(file), { recursive: true });
  // Renamed into place: a full disk must not leave half a file.
  fs.writeFileSync(`${file}.tmp`, content, { mode: 0o600 });
  fs.renameSync(`${file}.tmp`, file);
}

const on = Boolean(baseURL && KAW_LLM_MODELS);
const models = on ? JSON.parse(KAW_LLM_MODELS).map((m) => ({ ...m, context: m.contextWindow || 128000 })) : [];
// Each with the stand-in that the proxy swaps for the sandbox's key of the account. The file
// follows the accounts; the variable is what a controller from before it passes.
const accountsFile = process.env.KAW_ACCOUNTS_FILE || "/etc/kaw/accounts/accounts.json";
const listed = fs.existsSync(accountsFile) ? fs.readFileSync(accountsFile, "utf8") : KAW_ACCOUNTS;
const accounts = baseURL && listed ? JSON.parse(listed) : [];
const accountsFor = (harness) => accounts.filter((a) => a.harnesses.includes(harness));

const openCodeProvider = (name, apiKey, offered, extra) => ({
  name,
  ...extra,
  package: "@opencode/ai/providers/openai-compatible",
  settings: { baseURL, apiKey },
  models: Object.fromEntries(offered.map((m) => [m.name, { ...(m.label && { name: m.label }), limit: { context: m.context ?? m.contextWindow, output: m.maxOutputTokens } }])),
});
const openCode = {
  ...(on && { litellm: openCodeProvider("LiteLLM", "{env:LITELLM_API_KEY}", models, { env: ["LITELLM_API_KEY"] }) }),
  // No braces: OpenCode puts variables and files into "{...}".
  ...Object.fromEntries(accountsFor("opencode").map((a) => [`kaw-${a.id}`, openCodeProvider(a.label.replace(/[{}]/g, ""), a.key, a.models)])),
};
// The image's OPENCODE_CONFIG names this file; OpenCode adds it to the user's own.
// Also without a provider yet: it follows only a file that is there when it starts.
put(path.join(HOME, ".kaw/opencode.json"), baseURL ? JSON.stringify({ providers: openCode }) : undefined);
// omp finds extensions in its directory, next to the user's. A settings overlay naming them
// would replace their list.
const extensions = path.join(PI_CODING_AGENT_DIR || path.join(HOME, ".omp/agent"), "extensions");
put(path.join(extensions, "kaw-notes.js"), fs.readFileSync(path.join(__dirname, "omp-notes.js")));
// The same providers for omp, which its extension reads.
const ompProvider = (name, apiKey, offered) => ({
  name,
  baseUrl: baseURL,
  apiKey,
  api: "openai-completions",
  models: offered.map((m) => ({
    id: m.name,
    name: m.label ?? m.name,
    reasoning: Boolean(m.efforts?.length),
    ...(m.efforts?.length && { thinking: { efforts: m.efforts, defaultLevel: m.defaultEffort } }),
    input: ["text"],
    // LiteLLM counts the costs.
    cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
    contextWindow: m.context ?? m.contextWindow,
    maxTokens: m.maxOutputTokens,
  })),
});
const omp = {
  // omp takes the name of a variable for its value. Levels only in Claude Code and Codex.
  ...(on && { litellm: ompProvider("LiteLLM", "LITELLM_API_KEY", models.map(({ efforts, ...m }) => m)) }),
  ...Object.fromEntries(accountsFor("omp").map((a) => [`kaw-${a.id}`, ompProvider(a.label, a.key, a.models)])),
};
const ompOn = Object.keys(omp).length > 0;
put(path.join(HOME, ".kaw/omp.json"), ompOn ? JSON.stringify(omp) : undefined);
put(path.join(extensions, "kaw-litellm.js"), ompOn ? fs.readFileSync(path.join(__dirname, "omp-litellm.js")) : undefined);

// The thinking levels of a model as Paseo shows them; undefined leaves them to Paseo.
const effortLabels = { low: "Low", medium: "Medium", high: "High", xhigh: "Extra High", max: "Max" };
const thinking = (efforts, chosen) => efforts?.map((id) => ({ id, label: effortLabels[id] ?? id, ...(id === chosen && { isDefault: true }) }));

// Codex's own models, read when first needed.
let known;
function codexModels() {
  if (known) return known;
  // A home of its own: the user's may not be there yet.
  const home = fs.mkdtempSync(path.join(os.tmpdir(), "kaw-codex-"));
  known = JSON.parse(
    execFileSync("/usr/local/bin/codex", ["debug", "models", "--bundled"], {
      env: { ...process.env, CODEX_HOME: home },
      maxBuffer: 1 << 26,
      stdio: ["ignore", "pipe", "ignore"],
    }),
  ).models;
  fs.rmSync(home, { recursive: true, force: true });
  return known;
}

// What an account's model can do that Codex knows, such as one of OpenAI's.
const codexKnows = (name) => codexModels().find((b) => b.slug === name);

// Codex knows nothing of the other models. Their catalog entry is one of the pinned Codex's own,
// changed: without the hosted tools and whatever else only OpenAI's models can do.
function codexCatalog(offered, own) {
  const bundled = codexModels();
  const template = bundled.find((m) => m.use_responses_lite === false) ?? bundled[0];
  return JSON.stringify({
    models: offered.map((m) => ({
      ...((own && codexKnows(m.name)) || template),
      slug: m.name,
      display_name: m.name,
      description: m.name,
      context_window: m.context,
      max_context_window: m.context,
      visibility: "list",
      use_responses_lite: false,
      input_modalities: ["text"],
      supports_search_tool: false,
      supports_image_detail_original: false,
      additional_speed_tiers: [],
      service_tiers: [],
      availability_nux: null,
      upgrade: null,
    })),
  });
}

// Claude Code on LiteLLM, with a model for each of Claude's own names.
function claudeEntry(label, token, m, roles, own, atAnthropic) {
  return {
    label,
    env: {
      ANTHROPIC_BASE_URL: baseURL.replace(/\/v1$/, ""),
      ANTHROPIC_AUTH_TOKEN: token,
      // Not beside the token: a grant's key, or the user's.
      ANTHROPIC_API_KEY: "",
      CLAUDE_CODE_OAUTH_TOKEN: "",
      // The account's address and key, not those in the user's settings files (env there). Not
      // as --settings: of two of those Claude Code takes the last, and Paseo passes its own.
      CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST: "1",
      // Side tasks and subagents would ask for Claude's models, which the key may not use.
      ANTHROPIC_MODEL: m.name,
      ANTHROPIC_SMALL_FAST_MODEL: roles.haiku,
      ANTHROPIC_DEFAULT_HAIKU_MODEL: roles.haiku,
      ANTHROPIC_DEFAULT_SONNET_MODEL: roles.sonnet,
      ANTHROPIC_DEFAULT_OPUS_MODEL: roles.opus,
      CLAUDE_CODE_SUBAGENT_MODEL: m.name,
      // Claude Code knows its own models' sizes, which an account's are by their name.
      ...(!(own && m.name.startsWith("claude-")) && {
        CLAUDE_CODE_MAX_CONTEXT_TOKENS: String(m.context),
        CLAUDE_CODE_MAX_OUTPUT_TOKENS: String(m.maxOutputTokens),
      }),
      CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC: "1",
      // Auto mode has Anthropic judge tool calls, which other vendors don't: without this it
      // refuses them all. Claude Code then asks the model itself, until February 16, 2027.
      ...(!atAnthropic && { CLAUDE_CODE_AUTO_MODE_SERVER: "0" }),
    },
    // Web search is a tool of Anthropic's servers: LiteLLM's filter lets it through only to an
    // account there.
    ...(!atAnthropic && { disallowedTools: ["WebSearch"] }),
  };
}

function codexEntry(label, token, catalog) {
  return {
    label,
    // Paseo makes a model provider of these, which needs no sign-in to OpenAI.
    env: { OPENAI_BASE_URL: baseURL, OPENAI_API_KEY: token },
    command: ["/usr/local/bin/codex", "-c", `model_catalog_json=${JSON.stringify(catalog)}`],
    options: { web_search: "disabled" },
  };
}

// What the administrator's model is called beside the user's accounts: by its vendor, or by its
// own name where that is no known one's or two would be called the same.
const vendors = { anthropic: "Anthropic", deepseek: "DeepSeek", openai: "OpenAI" };
const vendorOf = (m) => vendors[Object.keys(vendors).find((id) => `${m.name.toLowerCase()}-`.startsWith(`${id}-`))];
function provided(m) {
  const vendor = vendorOf(m);
  const alone = models.filter((o) => o.harnesses?.length && vendorOf(o) === vendor).length === 1;
  return `Provided: ${vendor && alone ? vendor : m.name}`;
}

function entries() {
  const found = {};
  const listed = (offered) =>
    offered.map((m, i) => ({ id: m.name, label: m.label ?? m.name, ...(i === 0 && { isDefault: true }), ...(m.thinkingOptions && { thinkingOptions: m.thinkingOptions }) }));
  const add = (harness, name, offered, entry) => {
    const base = `kaw-${harness}-${name.toLowerCase().replace(/[^a-z0-9]+/g, "-")}`;
    let id = base;
    for (let i = 2; found[id]; i++) id = `${base}-${i}`;
    found[id] = { extends: harness, ...entry, models: listed(offered) };
  };

  // Only what the administrator names: LiteLLM drops the levels for many models.
  const offers = (harness) =>
    models.filter((m) => m.harnesses?.includes(harness)).map((m) => ({ ...m, thinkingOptions: thinking(m.efforts ?? [], undefined) }));
  for (const m of offers("claude")) {
    add("claude", m.name, [m], claudeEntry(`Claude · ${provided(m)}`, key, m, { haiku: m.name, sonnet: m.name, opus: m.name }));
  }
  for (const a of accountsFor("claude")) {
    const offered = a.models.map((m) => ({ ...m, context: m.contextWindow, thinkingOptions: thinking(m.efforts, m.defaultEffort) }));
    const role = (kind) => (offered.find((m) => m.name.includes(kind)) ?? offered[0]).name;
    const roles = { haiku: role("haiku"), sonnet: role("sonnet"), opus: role("opus") };
    add("claude", a.id, offered, claudeEntry(`Claude · ${a.label}`, a.key, offered[0], roles, true, a.atAnthropic));
  }

  // One catalog for the administrator's models, one per account: two may name the same model.
  const catalogs = new Set();
  const catalog = (file, offered, own) => {
    const at = path.join(HOME, ".kaw", file);
    put(at, codexCatalog(offered, own));
    catalogs.add(file);
    return at;
  };
  const codex = offers("codex");
  if (codex.length) {
    const at = catalog("codex-models.json", codex);
    for (const m of codex) add("codex", m.name, [m], codexEntry(`Codex · ${provided(m)}`, key, at));
  }
  for (const a of accountsFor("codex")) {
    const offered = a.models.map((m) => {
      const own = codexKnows(m.name);
      // As Paseo names Codex's levels.
      const levels = own?.supported_reasoning_levels.map(({ effort, description }) => ({
        id: effort,
        label: effort,
        description,
        ...(effort === own.default_reasoning_level && { isDefault: true }),
      }));
      return { ...m, context: m.contextWindow, thinkingOptions: levels ?? thinking(m.efforts, m.defaultEffort) };
    });
    add("codex", a.id, offered, codexEntry(`Codex · ${a.label}`, a.key, catalog(`codex-models-${a.id}.json`, offered, true)));
  }
  const kaw = path.join(HOME, ".kaw");
  for (const file of fs.existsSync(kaw) ? fs.readdirSync(kaw) : []) {
    if (/^codex-models.*\.json$/.test(file) && !catalogs.has(file)) put(path.join(kaw, file));
  }
  return found;
}

const file = path.join(PASEO_HOME || path.join(HOME, ".paseo"), "config.json");
const config = JSON.parse(fs.readFileSync(file, "utf8"));
const before = JSON.stringify(config);
const providers = { ...config.agents?.providers };
const ours = entries();
for (const id of Object.keys(providers)) {
  if (!/^kaw-(claude|codex)-/.test(id)) continue;
  // Where it shows is the user's to say. Not whether: the app has no switch for it any more, so
  // one that was off would stay so.
  const { order } = providers[id];
  if (ours[id] && order !== undefined) ours[id].order = order;
  delete providers[id];
}
config.agents = { ...config.agents, providers: { ...providers, ...ours } };
if (JSON.stringify(config) !== before) put(file, JSON.stringify(config, null, 2) + "\n");
