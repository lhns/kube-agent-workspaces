// Makes the provider "LiteLLM" for OpenCode and omp out of what the controller passes, at
// every start, since the models change. Both files are ours alone; the user's configuration
// is not touched. Without LiteLLM they are removed.
const fs = require("fs");
const path = require("path");

const { HOME, LITELLM_BASE_URL: baseURL, KAW_LLM_MODELS: models, PI_CODING_AGENT_DIR } = process.env;

function put(file, content) {
  if (content === undefined) return fs.rmSync(file, { force: true });
  fs.mkdirSync(path.dirname(file), { recursive: true });
  fs.writeFileSync(file, content);
}

const on = Boolean(baseURL && models);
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
            models: Object.fromEntries(
              JSON.parse(models).map((m) => [m.name, { limit: { context: 128000, output: m.maxOutputTokens } }]),
            ),
          },
        },
      })
    : undefined,
);
// omp finds extensions in its directory, next to the user's. A settings overlay naming it
// would replace their list.
put(
  path.join(PI_CODING_AGENT_DIR || path.join(HOME, ".omp/agent"), "extensions/kaw-litellm.js"),
  on ? fs.readFileSync(path.join(__dirname, "omp-litellm.js")) : undefined,
);
