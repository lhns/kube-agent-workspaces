"""Question 10a, 10d: a key whose aliases name one account's models, and a second LiteLLM user
for what a user pays themselves. Needs CONFIG=q10.yaml ./up.sh."""
import time

from lib import *

RUN = str(int(time.time()))
ROUTES = ["/chat/completions", "/v1/chat/completions", "/models", "/v1/models",
          "/v1/messages", "/v1/messages/count_tokens", "/v1/responses"]
CLEAN = "claude-opus-5-5"


def deploy(name):
    status, body = api("POST", "/model/new", {"model_name": name, "model_info": {"id": name.replace("/", "-")},
                                              "litellm_params": {
        "model": "custom_openai/mock", "api_base": "http://kaw-llm-mock:8000/v1", "api_key": "sk-mock-upstream",
        "input_cost_per_token": 0.000001, "output_cost_per_token": 0.000002}})
    print("model/new", name, status, "" if status == 200 else body)


def call(key, path, model):
    text = [{"role": "user", "content": "hi"}]
    body = {"/v1/chat/completions": {"messages": text}, "/v1/messages": {"messages": text, "max_tokens": 100},
            "/v1/messages/count_tokens": {"messages": text}, "/v1/responses": {"input": "hi"}}[path]
    mock_reset()
    status, _, text = request("POST", path, key, {"model": model, **body})
    return status, [e["model"] for e in mock_log()], text


mine, others = "u/x-%s/acc1/%s" % (RUN, CLEAN), "u/y-%s/acc1/%s" % (RUN, CLEAN)
deploy(mine)
deploy(others)
for user, budget in (("x-" + RUN, 1.0), ("x-%s.own" % RUN, None)):
    api("POST", "/user/new", {"user_id": user, "user_role": "internal_user", "auto_create_key": False,
                              **({"max_budget": budget} if budget else {})})
own = new_key(user_id="x-%s.own" % RUN, models=[mine], aliases={CLEAN: mine, "sneaky": others}, allowed_routes=ROUTES)

print("== a")
for path in ("/v1/chat/completions", "/v1/messages", "/v1/messages/count_tokens", "/v1/responses"):
    for label, model in (("alias", CLEAN), ("full name", mine), ("other user's", others), ("alias to other", "sneaky"),
                         ("shared", "mock")):
        status, at_mock, text = call(own, path, model)
        said = text[:150] if status not in (200, 403) else (
            json.loads(text).get("model") if status == 200 and path != "/v1/messages/count_tokens" else "")
        print("%-26s %-15s %s at provider=%s %s" % (path, label, status, at_mock, said))
for path in ("/v1/models", "/models"):
    status, _, text = request("GET", path, own)
    print("GET", path, status, [m["id"] for m in json.loads(text)["data"]] if status == 200 else text[:200])
for path in ("/v1/models/" + CLEAN, "/v1/models/" + others, "/model/info", "/v1/model/info"):
    status, _, text = request("GET", path, own)
    print("GET", path, status, text[:200])

print("== d")
settled_spend(own, quiet=20)
x, xown = (api("GET", "/user/info?user_id=" + u)[1]["user_info"] for u in ("x-" + RUN, "x-%s.own" % RUN))
print("key of x.own spent", spend(own), "| user x.own spent", xown["spend"], "| user x spent", x["spend"],
      "of", x["max_budget"])
logs = api("GET", "/spend/logs?user_id=x-%s.own" % RUN)[1]
print("spend log rows of x.own:", sorted({(r.get("model"), r.get("model_group"), r.get("model_id"), r.get("spend")) for r in logs}, key=str)[:6])
