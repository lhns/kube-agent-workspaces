// omp's provider "LiteLLM", from the workspace's variables. Put here at every start.
export default function (pi) {
  const { LITELLM_BASE_URL: baseUrl, KAW_LLM_MODELS: models } = process.env;
  if (!baseUrl || !models) return;
  pi.registerProvider("litellm", {
    name: "LiteLLM",
    baseUrl,
    apiKey: "LITELLM_API_KEY",
    api: "openai-completions",
    models: JSON.parse(models).map((m) => ({
      id: m.name,
      name: m.name,
      reasoning: false,
      input: ["text"],
      // LiteLLM counts the costs.
      cost: { input: 0, output: 0, cacheRead: 0, cacheWrite: 0 },
      contextWindow: m.contextWindow || 128000,
      maxTokens: m.maxOutputTokens,
    })),
  });
}
