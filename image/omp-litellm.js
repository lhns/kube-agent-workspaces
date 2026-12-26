// omp's providers of the platform: "LiteLLM" and one per account of the owner, as
// litellm-setup.js wrote them. Put here at every start.
import { readFileSync } from "node:fs";

export default function (pi) {
  let providers;
  try {
    providers = JSON.parse(readFileSync(`${process.env.HOME}/.kaw/omp.json`, "utf8"));
  } catch {
    return;
  }
  for (const [id, provider] of Object.entries(providers)) pi.registerProvider(id, provider);
}
