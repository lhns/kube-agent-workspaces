// omp has no system-wide context file: adds the image's notes about the sandbox to the system
// prompt. Put into omp's extensions at every start.
import { readFileSync } from "node:fs";

export default function (pi) {
  pi.on("before_agent_start", (event) => ({
    systemPrompt: [...event.systemPrompt, readFileSync("/etc/kaw/agent-notes.md", "utf8")],
  }));
}
