"""Q9: what a workspace key can reach. The key is made as ADR 0018 would: of an ordinary user, one model."""
import time

from lib import *

api("POST", "/user/new", {"user_id": "alice", "user_role": "internal_user", "auto_create_key": False})
key = new_key(user_id="alice", models=[MODEL], max_budget=1.0, key_alias="ws-alice-%d" % time.time())
other = new_key(user_id="carol", models=[MODEL], key_alias="ws-carol-%d" % time.time(), metadata={"secret": "carols"})
chat(other, "ok")


def show(method, path, body=None, note=""):
    status, _, text = request(method, path, key, body)
    print("%-6s %-44s %s %s %s" % (method, path, status, note, text[:230].replace("\n", " ")))
    return status, text


print("== routes")
for path in ("/models", "/v1/models", "/model/info", "/v1/model/info", "/model_group/info", "/key/info",
             "/key/info?key=" + other, "/key/list", "/key/list?return_full_object=true&user_id=carol",
             "/user/info", "/user/info?user_id=carol", "/user/list", "/team/list", "/spend/logs",
             "/spend/logs?api_key=" + other, "/spend/logs?user_id=carol", "/spend/keys", "/spend/users",
             "/spend/tags", "/global/spend", "/global/spend/keys", "/global/spend/report",
             "/user/daily/activity?start_date=2026-01-01&end_date=2027-01-01", "/budget/list", "/health",
             "/health/readiness", "/metrics", "/routes", "/get/config/callbacks", "/settings", "/", "/openapi.json",
             "/ui", "/sso/key/generate", "/public/model_hub"):
    show("GET", path)

print("\n== changes")
show("POST", "/key/generate", {}, "new key")
show("POST", "/key/generate", {"max_budget": 1000000, "models": []}, "new key, no limits")
show("POST", "/key/update", {"key": key, "max_budget": 1000000}, "raise own budget")
show("POST", "/key/update", {"key": key, "models": []}, "all models")
show("POST", "/key/regenerate", {"key": key, "max_budget": 1000000}, "regenerate self")
show("POST", "/key/" + key + "/regenerate", {}, "regenerate self")
show("POST", "/key/%s/reset_spend" % key, {"reset_to": 0}, "reset own spend")
show("POST", "/key/delete", {"keys": [other]}, "delete another's")
show("POST", "/key/block", {"key": other}, "block another's")
show("POST", "/user/update", {"user_id": "alice", "max_budget": 1000000}, "raise own user budget")
show("POST", "/user/new", {"user_id": "mallory"}, "new user")
show("POST", "/team/new", {"team_alias": "mine"}, "new team")
show("POST", "/model/new", {"model_name": "x", "litellm_params": {"model": "openai/x"}}, "new model")
show("POST", "/config/update", {}, "config")
print("still the same budget and models:", {f: key_info(key).get(f) for f in ("max_budget", "models", "spend")})
print("carol's key still works:", chat(other, "ok")[0])

print("\n== other models")
for model in ("kaw-unpriced", "openai/gpt-4o", "deepseek/deepseek-chat"):
    print(model, chat(key, "ok", model=model)[::2])
for path, body in (("/v1/completions", {"model": "kaw-unpriced", "prompt": "hi"}),
                   ("/v1/embeddings", {"model": "kaw-unpriced", "input": "hi"})):
    show("POST", path, body)
show("POST", "/deepseek/chat/completions", {"model": "deepseek-chat", "messages": []}, "pass-through")
show("POST", "/openai/v1/chat/completions", {"model": "gpt-4o", "messages": []}, "pass-through")
show("POST", "/utils/transform_request", {"call_type": "completion", "request_body": {"model": MODEL, "messages": []}})

print("\n== own api_base / api_key in the request")
canary = "http://kaw-llm-canary:8000/v1"
for name, extra in {
    "api_base": {"api_base": canary},
    "base_url": {"base_url": canary},
    "api_base + api_key": {"api_base": canary, "api_key": "sk-mine"},
    "api_key only": {"api_key": "sk-mine"},
    "extra_body.api_base": {"extra_body": {"api_base": canary}},
    "litellm_params.api_base": {"litellm_params": {"api_base": canary}},
    "user_config": {"user_config": {"model_list": [{"model_name": MODEL, "litellm_params": {
        "model": MODEL, "api_base": canary, "api_key": "sk-mine"}}]}},
    "fallbacks": {"fallbacks": [{"model": "kaw-unpriced", "api_base": canary}]},
    "mock_response": {"mock_response": "free"},
    "input_cost_per_token=0": {"input_cost_per_token": 0, "output_cost_per_token": 0},
    "custom_llm_provider": {"custom_llm_provider": "openai"},
    "extra_headers": {"extra_headers": {"x-evil": "1"}},
    "tags": {"tags": ["x"]},
}.items():
    mock_reset()
    mock_reset("kaw-llm-canary")
    status, headers, text = chat(key, "ok", extra=extra)
    hit = mock_log("kaw-llm-canary")
    print("%-26s %s cost=%s canary=%s mock_auth=%s %s" % (
        name, status, headers.get("x-litellm-response-cost"), [e["auth"] for e in hit],
        [e["auth"] for e in mock_log()], text[:160] if status != 200 else ""))
