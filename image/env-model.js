// A stand-in model for image/test.sh that asks each harness for one shell command, which records
// the names of the variables the command got: the stand-ins of the platform have to be among
// them. It speaks Anthropic's messages, OpenAI's responses and chat completions, streamed. What
// model, key and thinking level each request had is in /tmp/env-model.seen.
"use strict";
const fs = require("fs");

// Each call writes a file of its own, /tmp/env-names-1, -2, …
let calls = 0;

const record = () => `env | cut -d= -f1 > /tmp/env-names-${++calls}`;

// Codex with its own newest models has one tool, which runs JavaScript that calls the shell.
function script(input) {
  const offered = input.filter((i) => i.type === "additional_tools").flatMap((i) => i.tools).flatMap((t) => t.tools || [t]);
  if (!offered.some((t) => t.type === "custom" && t.name === "exec")) return undefined;
  return { name: "exec", input: `await tools.exec_command({ cmd: ${JSON.stringify(record())} });` };
}

// The arguments of whatever shell tool the harness offers.
function shell(tools) {
  const tool = tools.find((t) => ["Bash", "bash", "exec_command", "shell", "shell_command"].includes(t.name));
  if (!tool) return undefined;
  const command = record();
  const args = {
    Bash: { command },
    bash: { command, description: "names of the variables" },
    exec_command: { cmd: command },
    // Codex's takes a list, OpenCode's a line.
    shell: (tool.parameters || tool.input_schema)?.properties?.command?.type === "array" ? { command: ["bash", "-c", command] } : { command },
    shell_command: { command },
  }[tool.name];
  return { name: tool.name, args: JSON.stringify(args) };
}

require("http")
  .createServer((req, res) => {
    let body = "";
    req.on("data", (d) => (body += d));
    req.on("end", () => {
      const path = req.url.split("?")[0];
      const request = JSON.parse(body || "{}");
      const tools = (request.tools || []).map((t) => t.function || t);
      const history = [request.messages, request.input].flatMap((list) => (Array.isArray(list) ? list : []));
      // Once: after its result there is nothing more to ask.
      const asked = history.some(
        (m) => m.role === "tool" || /_call_output$/.test(m.type) || (Array.isArray(m.content) && m.content.some((c) => c.type === "tool_result")),
      );
      if (process.env.KAW_STANDIN_DUMP) fs.appendFileSync("/tmp/env-model.requests", body + "\n");
      const call = asked ? undefined : (script(Array.isArray(request.input) ? request.input : []) ?? shell(tools));
      const effort = request.output_config?.effort ?? request.reasoning?.effort ?? request.reasoning_effort;
      fs.appendFileSync("/tmp/env-model.seen", `${request.model} ${req.headers.authorization} ${effort}\n`);
      fs.appendFileSync("/tmp/env-model.log", `${path} ${tools.map((t) => t.name || t.type).join(",")} ${call ? `${call.name} ${calls}` : "-"}\n`);
      res.writeHead(200, { "content-type": "text/event-stream" });
      const send = (data, event) => res.write(`${event ? `event: ${event}\n` : ""}data: ${JSON.stringify(data)}\n\n`);
      if (path.endsWith("/messages")) {
        const say = (type, more) => send({ type, ...more }, type);
        const usage = { input_tokens: 1, output_tokens: 1 };
        say("message_start", { message: { id: "msg_1", type: "message", role: "assistant", model: request.model, content: [], stop_reason: null, usage } });
        say("content_block_start", { index: 0, content_block: call ? { type: "tool_use", id: "toolu_1", name: call.name, input: {} } : { type: "text", text: "" } });
        say("content_block_delta", { index: 0, delta: call ? { type: "input_json_delta", partial_json: call.args } : { type: "text_delta", text: "done" } });
        say("content_block_stop", { index: 0 });
        say("message_delta", { delta: { stop_reason: call ? "tool_use" : "end_turn" }, usage });
        say("message_stop", {});
      } else if (path.endsWith("/responses")) {
        const say = (type, more) => send({ type, ...more }, type);
        const item = call
          ? call.input !== undefined
            ? { type: "custom_tool_call", id: "ctc_1", call_id: "call_1", name: call.name, input: call.input, status: "completed" }
            : { type: "function_call", id: "fc_1", call_id: "call_1", name: call.name, arguments: call.args, status: "completed" }
          : { type: "message", id: "msg_1", role: "assistant", status: "completed", content: [{ type: "output_text", text: "done" }] };
        say("response.created", { response: { id: "resp_1" } });
        say("response.output_item.done", { output_index: 0, item });
        say("response.completed", { response: { id: "resp_1", output: [item], usage: { input_tokens: 1, output_tokens: 1, total_tokens: 2 } } });
      } else {
        const chunk = (delta, finish) => send({ id: "chatcmpl-1", object: "chat.completion.chunk", created: 1, model: request.model, choices: [{ index: 0, delta, finish_reason: finish }] });
        chunk(call ? { role: "assistant", tool_calls: [{ index: 0, id: "call_1", type: "function", function: { name: call.name, arguments: call.args } }] } : { role: "assistant", content: "done" }, null);
        chunk({}, call ? "tool_calls" : "stop");
        res.write("data: [DONE]\n\n");
      }
      res.end();
    });
  })
  .listen(8999);
