// A stand-in for Claude Code as Paseo runs it (test/plugin-ui.sh): its stream protocol as far as a
// turn needs it. Signed in is a login in ~/.claude, or an account's token in the environment; a
// turn without either fails as the real command's does, and so does an account's after
// /tmp/refused was made.
const fs = require("fs");
const send = (message) => process.stdout.write(JSON.stringify(message) + "\n");
const session = require("crypto").randomUUID();
let turns = 0;
require("readline")
  .createInterface({ input: process.stdin })
  .on("line", (line) => {
    const message = JSON.parse(line);
    if (message.type === "control_request") {
      const response = { commands: [], agents: [], models: [], account: {}, output_style: "default", available_output_styles: ["default"] };
      return send({ type: "control_response", response: { subtype: "success", request_id: message.request_id, response } });
    }
    if (message.type !== "user") return;
    const turn = ++turns;
    const account = Boolean(process.env.ANTHROPIC_AUTH_TOKEN);
    let text = "Done.";
    let failed = false;
    if (account && fs.existsSync("/tmp/refused")) {
      text = "Failed to authenticate. API Error: 401 Invalid bearer token";
      failed = true;
    } else if (!account && !fs.existsSync(`${process.env.HOME}/.claude/.credentials.json`)) {
      text = "Not logged in · Please run /login";
      failed = true;
    }
    const model = "claude-opus-5-6";
    send({ type: "system", subtype: "init", session_id: session, permissionMode: "default", model });
    send({
      type: "assistant",
      session_id: session,
      parent_tool_use_id: null,
      uuid: require("crypto").randomUUID(),
      message: { id: `${session}-${turn}`, role: "assistant", model: failed ? "<synthetic>" : model, content: [{ type: "text", text }], stop_reason: "stop_sequence", usage: { input_tokens: 0, output_tokens: 0 } },
      ...(failed ? { error: "authentication_failed" } : {}),
    });
    send({
      type: "result",
      subtype: "success",
      session_id: session,
      duration_ms: 1,
      duration_api_ms: 0,
      is_error: failed,
      num_turns: 1,
      result: text,
      total_cost_usd: 0,
      usage: { input_tokens: 0, output_tokens: 0 },
      modelUsage: {},
      permission_denials: [],
    });
  });
