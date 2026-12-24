// The image's files in the home directory, written at every start: the provider "LiteLLM" for
// OpenCode and omp out of what the controller passes, since the models change, and omp's notes
// about the sandbox. They are ours alone; the user's configuration is not touched. Without
// LiteLLM the provider's files are removed.
// A model the administrator offers in Claude Code or Codex also gets an entry of its own in
// Paseo's config.json, "kaw-...". The harness's own entry, with the user's sign-in, stays.
const fs = require("fs");
const os = require("os");
const path = require("path");
const { execFileSync } = require("child_process");

const { HOME, PASEO_HOME, LITELLM_BASE_URL: baseURL, LITELLM_API_KEY: key, KAW_LLM_MODELS, PI_CODING_AGENT_DIR } = process.env;

function put(file, content) {
  if (content === undefined) return fs.rmSync(file, { force: true });
  fs.mkdirSync(path.dirname(file), { recursive: true });
  // Renamed into place: a full disk must not leave half a file.
  fs.writeFileSync(`${file}.tmp`, content, { mode: 0o600 });
  fs.renameSync(`${file}.tmp`, file);
}

const on = Boolean(baseURL && KAW_LLM_MODELS);
const models = on ? JSON.parse(KAW_LLM_MODELS).map((m) => ({ ...m, context: m.contextWindow || 128000 })) : [];
// The image's OPENCODE_CONFIG names this file; OpenCode adds it to the user's own.
put(
  path.join(HOME, ".kaw/opencode.json"),
  on
    ? JSON.stringify({
        providers: {
          litellm: {
            name: "LiteLLM",
            env: ["LITELLM_API_KEY"],
            package: "@opencode/ai/providers/openai-compatible",
            settings: { baseURL, apiKey: "{env:LITELLM_API_KEY}" },
            models: Object.fromEntries(models.map((m) => [m.name, { limit: { context: m.context, output: m.maxOutputTokens } }])),
          },
        },
      })
    : undefined,
);
// omp finds extensions in its directory, next to the user's. A settings overlay naming them
// would replace their list.
const extensions = path.join(PI_CODING_AGENT_DIR || path.join(HOME, ".omp/agent"), "extensions");
put(path.join(extensions, "kaw-notes.js"), fs.readFileSync(path.join(__dirname, "omp-notes.js")));
put(path.join(extensions, "kaw-litellm.js"), on ? fs.readFileSync(path.join(__dirname, "omp-litellm.js")) : undefined);

// Codex knows nothing of these models. Its catalog entry is one of the pinned Codex's own,
// changed: without the hosted tools and whatever else only OpenAI's models can do.
function codexCatalog(offered) {
  // A home of its own: the user's may not be there yet.
  const home = fs.mkdtempSync(path.join(os.tmpdir(), "kaw-codex-"));
  const bundled = JSON.parse(
    execFileSync("/usr/local/bin/codex", ["debug", "models", "--bundled"], {
      env: { ...process.env, CODEX_HOME: home },
      maxBuffer: 1 << 26,
      stdio: ["ignore", "pipe", "ignore"],
    }),
  ).models;
  fs.rmSync(home, { recursive: true, force: true });
  const template = bundled.find((m) => m.use_responses_lite === false) ?? bundled[0];
  return JSON.stringify({
    models: offered.map((m) => ({
      ...template,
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

function entries() {
  const found = {};
  const offers = (harness) => models.filter((m) => m.harnesses?.includes(harness));
  const add = (harness, m, entry) => {
    const base = `kaw-${harness}-${m.name.toLowerCase().replace(/[^a-z0-9]+/g, "-")}`;
    let id = base;
    for (let i = 2; found[id]; i++) id = `${base}-${i}`;
    found[id] = { extends: harness, ...entry, models: [{ id: m.name, label: m.name, isDefault: true }] };
  };

  for (const m of offers("claude")) {
    add("claude", m, {
      label: `Claude Code · ${m.name}`,
      env: {
        ANTHROPIC_BASE_URL: baseURL.replace(/\/v1$/, ""),
        ANTHROPIC_AUTH_TOKEN: key,
        // Not beside the token: a grant's key, or the user's.
        ANTHROPIC_API_KEY: "",
        CLAUDE_CODE_OAUTH_TOKEN: "",
        // Side tasks and subagents would ask for Claude's models, which the key may not use.
        ANTHROPIC_MODEL: m.name,
        ANTHROPIC_SMALL_FAST_MODEL: m.name,
        ANTHROPIC_DEFAULT_HAIKU_MODEL: m.name,
        ANTHROPIC_DEFAULT_SONNET_MODEL: m.name,
        ANTHROPIC_DEFAULT_OPUS_MODEL: m.name,
        CLAUDE_CODE_SUBAGENT_MODEL: m.name,
        CLAUDE_CODE_MAX_CONTEXT_TOKENS: String(m.context),
        CLAUDE_CODE_MAX_OUTPUT_TOKENS: String(m.maxOutputTokens),
        CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC: "1",
      },
      // Web search is a tool of Anthropic's servers.
      disallowedTools: ["WebSearch"],
    });
  }

  const codex = offers("codex");
  const catalog = path.join(HOME, ".kaw/codex-models.json");
  put(catalog, codex.length ? codexCatalog(codex) : undefined);
  for (const m of codex) {
    add("codex", m, {
      label: `Codex · ${m.name}`,
      // Paseo makes a model provider of these, which needs no sign-in to OpenAI.
      env: { OPENAI_BASE_URL: baseURL, OPENAI_API_KEY: key },
      command: ["/usr/local/bin/codex", "-c", `model_catalog_json=${JSON.stringify(catalog)}`],
      options: { web_search: "disabled" },
    });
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
  // Whether it shows, and where, is the user's to say.
  const { enabled, order } = providers[id];
  if (ours[id]) Object.assign(ours[id], enabled !== undefined && { enabled }, order !== undefined && { order });
  delete providers[id];
}
config.agents = { ...config.agents, providers: { ...providers, ...ours } };
if (JSON.stringify(config) !== before) put(file, JSON.stringify(config, null, 2) + "\n");
