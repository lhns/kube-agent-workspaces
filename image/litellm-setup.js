// The image's files in the home directory, written at every start: the provider "LiteLLM" for
// OpenCode and omp out of what the controller passes, since the models change, and omp's notes
// about the sandbox. They are ours alone; the user's configuration is not touched. Without
// LiteLLM the provider's files are removed.
const fs = require("fs");
const path = require("path");

const { HOME, LITELLM_BASE_URL: baseURL, KAW_LLM_MODELS: models, PI_CODING_AGENT_DIR } = process.env;

function put(file, content) {
  if (content === undefined) return fs.rmSync(file, { force: true });
  fs.mkdirSync(path.dirname(file), { recursive: true });
  // Renamed into place: a full disk must not leave half a file.
  fs.writeFileSync(`${file}.tmp`, content);
  fs.renameSync(`${file}.tmp`, file);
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
// omp finds extensions in its directory, next to the user's. A settings overlay naming them
// would replace their list.
const extensions = path.join(PI_CODING_AGENT_DIR || path.join(HOME, ".omp/agent"), "extensions");
put(path.join(extensions, "kaw-notes.js"), fs.readFileSync(path.join(__dirname, "omp-notes.js")));
put(path.join(extensions, "kaw-litellm.js"), on ? fs.readFileSync(path.join(__dirname, "omp-litellm.js")) : undefined);
