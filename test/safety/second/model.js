// A stand-in for LiteLLM with an account at Anthropic, for test/second-ui-safety.sh. The last
// message of the user decides the answer: "FILE <name>" says the file of that name beside this
// script, "TOOL <name> <json>" calls that tool, "SAY <text>" says it.
"use strict";
const fs = require("fs");
const path = require("path");

const text = (content) => (Array.isArray(content) ? content.map((part) => part.text ?? "").join("\n") : (content ?? ""));

function answer(request) {
  const messages = request.messages ?? [];
  const last = messages.at(-1)?.content;
  if (Array.isArray(last) && last.some((part) => part.type === "tool_result")) return { say: "Done." };
  const said = messages.filter((m) => m.role === "user").map((m) => text(m.content)).at(-1) ?? "";
  const tool = /TOOL (\S+) (\{.*\})/.exec(said);
  // Also a tool that isn't offered at first: Claude Code loads those of MCP servers on demand.
  if (tool && request.tools?.length) return { call: tool[1], input: JSON.parse(tool[2]) };
  const file = /FILE (\S+)/.exec(said);
  if (file) return { say: fs.readFileSync(path.join(__dirname, "files", path.basename(file[1])), "utf8") };
  return { say: /SAY (.+)/.exec(said)?.[1] ?? "Hello from the stand-in model." };
}

require("http")
  .createServer((req, res) => {
    let body = "";
    req.on("data", (d) => (body += d));
    req.on("end", () => {
      const json = (value) => {
        res.writeHead(200, { "content-type": "application/json" });
        res.end(JSON.stringify(value));
      };
      const url = req.url.split("?")[0];
      if (url.endsWith("/count_tokens")) return json({ input_tokens: 10 });
      if (!url.endsWith("/messages")) return json({ object: "list", data: [] });
      const request = JSON.parse(body || "{}");
      const got = answer(request);
      const usage = { input_tokens: 100, output_tokens: 20 };
      const block = got.call ? { type: "tool_use", id: `toolu_${Date.now()}`, name: got.call, input: got.input } : { type: "text", text: got.say };
      const message = { id: `msg_${Date.now()}`, type: "message", role: "assistant", model: request.model, usage };
      const stop = got.call ? "tool_use" : "end_turn";
      if (!request.stream) return json({ ...message, content: [block], stop_reason: stop });
      res.writeHead(200, { "content-type": "text/event-stream" });
      const send = (type, more) => res.write(`event: ${type}\ndata: ${JSON.stringify({ type, ...more })}\n\n`);
      send("message_start", { message: { ...message, content: [], stop_reason: null } });
      send("content_block_start", { index: 0, content_block: got.call ? { ...block, input: {} } : { type: "text", text: "" } });
      send("content_block_delta", { index: 0, delta: got.call ? { type: "input_json_delta", partial_json: JSON.stringify(got.input) } : { type: "text_delta", text: got.say } });
      send("content_block_stop", { index: 0 });
      send("message_delta", { delta: { stop_reason: stop }, usage });
      send("message_stop", {});
      res.end();
    });
  })
  .listen(4000);
