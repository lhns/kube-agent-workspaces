"""The chart's filter by itself: python3 -m unittest discover -s test/litellm -p 'filter_test.py'

The requests have the shapes that the harnesses of the image send (Claude Code 2.1.354);
test/harness-requests runs the harnesses themselves."""
import copy
import unittest

from filter_alone import MASTER, load, refusal

PLAN, KEY = "sk-ant-oat01-made-up", "sk-ant-api03-made-up"
PRICED = {"search_context_cost_per_query": {"search_context_size_medium": 0.01}}
OWN = {"claude-opus-5-6": "u/x/a1/claude-opus-5-6", "deepseek": "u/x/a2/deepseek"}
FILTER = load(OWN, {
    "u/x/a1/claude-opus-5-6": {"model": "anthropic/claude-opus-5-6", "api_key": PLAN},
    "u/x/a2/deepseek": {"model": "deepseek/deepseek-v4-pro", "api_key": "sk-x", **PRICED},
    "u/x/a3/gpt": {"model": "openai/gpt", "api_key": "sk-x", **PRICED},
    "u/x/a4/priced": {"model": "anthropic/claude-opus-5-6", "api_key": KEY, **PRICED},
    "u/x/a4/listed": {"model": "anthropic/claude-listed", "api_key": KEY},
    "u/x/a4/no-search": {"model": "anthropic/claude-no-search", "api_key": KEY},
    "u/x/a4/free": {"model": "anthropic/unknown", "api_key": KEY, "input_cost_per_token": 0},
    "claude-shared": {"model": "anthropic/claude-opus-5-6", "api_key": KEY, **PRICED},
})
CACHE = {"type": "ephemeral"}
SAFEGUARDS = [{"type": "dangerous_tool_use", "classifier_context": {
    "v": 1, "permission_mode": "auto", "platform": "linux", "live_cwd": "/workspace", "home_dir": "/home/paseo",
    "trusted_directories": {"primary": {"path": "/workspace", "resolved": ["/workspace"]}, "additional": [], "network": []},
    "rules": {"allow": [], "ask": [], "deny": []}, "auto_mode": {"allow": [], "environment": [], "hard_deny": [], "soft_deny": []},
    "git_state": {"cwd": "/workspace", "branch": None, "visibility": {"origin": None, "remotes": []}},
    "prior_turn_context": [{"tool_use_ids": ["toolu_1"], "context": {"platform": "linux"}}]}}]
SEARCH = {"type": "web_search_20250305", "name": "web_search", "max_uses": 8}
TURN = {
    "model": "claude-opus-5-6", "max_tokens": 128000, "stream": True, "metadata": {"user_id": '{"session_id":"x","cc_entrypoint":"sdk-ts"}'},
    "system": [{"type": "text", "text": "x-anthropic-billing-header: x"}, {"type": "text", "text": "s", "cache_control": CACHE}],
    "thinking": {"type": "adaptive", "display": "updates"}, "output_config": {"effort": "high"},
    "context_management": {"edits": [{"type": "clear_thinking_20251015", "keep": "all"}]},
    "tools": [{"name": "Bash", "description": "d", "input_schema": {"type": "object"}},
              {"name": "WebFetch", "description": "d", "input_schema": {"type": "object"}, "defer_loading": True}],
    "safeguards": SAFEGUARDS,
    "messages": [
        {"role": "user", "content": [{"type": "text", "text": "hi"}]},
        {"role": "system", "content": [{"type": "text", "text": "# Environment", "cache_control": CACHE}], "output_config": {"effort": "high"}},
        {"role": "assistant", "content": [{"type": "thinking", "thinking": "hm", "signature": "s"},
                                          {"type": "tool_use", "id": "toolu_1", "name": "ToolSearch", "input": {"query": "x"}}]},
        {"role": "user", "content": [{"type": "tool_result", "tool_use_id": "toolu_1", "is_error": False,
                                      "content": [{"type": "tool_reference", "tool_name": "WebFetch"}]}]},
        {"role": "system", "content": "a reminder"},
        {"role": "system", "content": [], "output_config": {"effort": "low"}},
        {"role": "user", "content": [{"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": "eA=="}}]},
    ],
}


def turn(**changes):
    return {**copy.deepcopy(TURN), **changes}


def with_message(**message):
    return turn(messages=[{"role": "user", "content": "hi"}, message])


class Filter(unittest.TestCase):
    def allowed(self, body, path="/v1/messages", **call):
        self.assertIsNone(refusal(FILTER, path, body, **call))

    def refused(self, body, why, path="/v1/messages", **call):
        self.assertIn(why, refusal(FILTER, path, body, **call) or "let through: " + str(body)[:300])

    def test_claude_code(self):
        self.allowed(turn(), query="beta=true")
        self.allowed(turn(model="claude-shared"))
        self.allowed({k: TURN[k] for k in ("model", "messages", "tools")}, path="/v1/messages/count_tokens", query="beta=true")
        for effort in ("low", "medium", "high", "xhigh", "max", None):
            self.allowed(with_message(role="system", content=[], output_config={"effort": effort}))
            self.allowed(with_message(role="system", content=[], output_config=None))

    def test_effort_of_a_message(self):
        for config in ({"effort": "low", "format": {}}, {"task_budget": 1}, {"effort": {"a": 1}}, {"effort": 1}, [], "low", 0, False):
            self.refused(with_message(role="system", content=[], output_config=config), "output_config of a message")
        for role in ("user", "assistant"):
            self.refused(with_message(role=role, content="a", output_config={"effort": "low"}), "a field of a %s message" % role)
        for field in ("clear_at", "metadata", "api_base", "provider_specific_fields"):
            self.refused(with_message(role="system", content="a", **{field: "x"}), "a field of a system message")

    def test_safeguards(self):
        self.allowed(turn(safeguards=[]))
        self.allowed(turn(safeguards=None))
        for value in ("x", {}, 1, True):
            self.refused(turn(safeguards=value), "safeguards that is not a list")
        for item in ("x", None, {}, {"type": "other"}, {"type": ["dangerous_tool_use"]}, {**SAFEGUARDS[0], "classifier_model": "m"},
                     {**SAFEGUARDS[0], "api_base": "http://example.com"}, {"type": "dangerous_tool_use", "classifier_context": "x"},
                     {"type": "dangerous_tool_use", "classifier_context": None}):
            self.refused(turn(safeguards=[*SAFEGUARDS, item]), "this safeguard")
        self.refused({"model": "m", "messages": [], "safeguards": SAFEGUARDS}, '"safeguards"', path="/v1/messages/count_tokens")
        self.refused({"model": "m", "messages": [], "safeguards": SAFEGUARDS}, '"safeguards"', path="/v1/chat/completions")
        self.refused(TURN, "this route", path="/v1/messages/evaluate_safeguards")

    def test_web_search(self):
        def search(model="claude-opus-5-6", **tool):
            return {"model": model, "max_tokens": 9, "messages": [], "tools": [{**SEARCH, **tool}]}
        self.allowed(search())
        self.allowed(search(allowed_domains=["example.com"]))
        for model in (OWN["claude-opus-5-6"], "u/x/a4/priced", "u/x/a4/listed"):
            self.allowed(search(model=model))
        # The administrator's models, other vendors, searches that would count as $0, unknown models, no model.
        for model in ("claude-shared", "deepseek", "u/x/a3/gpt", "u/x/a4/no-search", "u/x/a4/free", "u/x/a9/gone", "", "claude-opus-5-6-x"):
            self.refused(search(model=model), "web search with this model")
        self.refused(turn(model="claude-shared", tools=[*TURN["tools"], SEARCH]), "web search with this model")
        self.refused({k: v for k, v in search().items() if k != "model"}, "web search with this model")
        self.refused(search(), "no such key", key="sk-unknown")
        for tool in ({"max_uses": "8"}, {"max_uses": True}, {"max_uses": None}, {"allowed_domains": "x"}, {"blocked_domains": [1]},
                     {"allowed_callers": ["code_execution_20260120"]}, {"api_base": "x"}, {"name": {}}):
            self.refused(search(**tool), "is not allowed")
        for kind in ("web_search_20260209", "web_search_20260318", "web_search", "web_fetch_20250910", "code_execution_20250825",
                     "advisor_20260301", "mcp", "mcp_toolset"):
            self.refused(search(type=kind), "a tool of this type")
        for path, body in (("/v1/chat/completions", {"model": "claude-opus-5-6", "messages": [], "tools": [SEARCH]}),
                           ("/v1/responses", {"model": "claude-opus-5-6", "input": "x", "tools": [SEARCH]})):
            self.refused(body, "a tool of this type", path=path)

    def test_what_a_beta_unlocks(self):
        """The anthropic-beta header isn't looked at: what it unlocks needs one of these."""
        for field in ("mcp_servers", "container", "speed", "thread", "fallbacks", "service_tier", "inference_geo", "compaction",
                      "diagnostics", "output_format", "cache_control"):
            self.refused(turn(**{field: "x"}), 'the field "%s"' % field)
        self.refused(with_message(role="system", content=[{"type": "tool_addition", "tool": {"type": "custom", "name": "x"}}]), "a tool added by a message")
        self.refused(turn(context_management={"edits": [{"type": "compact_20260112"}]}), "this context_management")

    def test_the_call(self):
        self.refused({"kaw_probe": True}, '"kaw_probe" is not allowed in the request', key=MASTER)
        self.refused(turn(), "the header x-litellm-tags", headers=[("content-type", "application/json"), ("X-LiteLLM-Tags", "x")])
        self.refused(turn(), "this query string", query="beta=true&api_key=x")
        self.refused(turn(), "a content type", headers=[("content-type", "text/plain")])
        self.refused(b'{"model":"a","model":"b"}', "each name once")


if __name__ == "__main__":
    unittest.main()
