// A stand-in for an agent (test/browser-safety.sh): the Agent Client Protocol as far as one
// answer needs it. Its answer holds an outside image.
const answer = "# Agent says\n\nA picture: ![outside picture](http://outside:9000/agent-img?secret=marker)";
const send = (message) => process.stdout.write(JSON.stringify({ jsonrpc: "2.0", ...message }) + "\n");
require("readline")
  .createInterface({ input: process.stdin })
  .on("line", (line) => {
    const { id, method, params } = JSON.parse(line);
    if (id === undefined || !method) return;
    if (method === "initialize") return send({ id, result: { protocolVersion: 1, agentCapabilities: {} } });
    if (method === "session/new") return send({ id, result: { sessionId: "stub" } });
    if (method === "session/prompt") {
      const update = { sessionUpdate: "agent_message_chunk", content: { type: "text", text: answer } };
      send({ method: "session/update", params: { sessionId: params.sessionId, update } });
      return send({ id, result: { stopReason: "end_turn" } });
    }
    send({ id, error: { code: -32601, message: "not here" } });
  });
