"""Accounts per user. Run by accounts.sh: "first", then "restarted" and "emptied" after
LiteLLM was restarted, the last time with an empty database."""
import json
import sys

from lib import *

ROUTES = ["/chat/completions", "/v1/chat/completions", "/models", "/v1/models",
          "/v1/messages", "/v1/messages/count_tokens", "/v1/responses"]
CLEAN = "claude-opus-5-5"
TEXT = [{"role": "user", "content": "hi"}]
BODIES = {"/v1/chat/completions": {"messages": TEXT}, "/v1/messages": {"messages": TEXT, "max_tokens": 50},
          "/v1/responses": {"input": "hi"}}
PRICE = {"input_cost_per_token": 0.000001, "output_cost_per_token": 0.000002}
ACCOUNTS = ("work", "home")


def show(*what):
    print(*what, flush=True)


def deploy(account, secret="sk-made-up-", model=CLEAN, version="1", **extra):
    name = "u/x/%s/%s" % (account, model)
    status, body = api("POST", "/model/new", {
        "model_name": name, "model_info": {"id": name.replace("/", "_"), "kaw_version": version},
        "litellm_params": {"model": "custom_openai/mock", "api_base": "http://kaw-llm-mock:8000/v1",
                           "api_key": secret + account, **PRICE, **extra}})
    return status, body, name


def key_for(account, value):
    name = "u/x/%s/%s" % (account, CLEAN)
    return new_key(key=value, user_id="x.own", models=[name], aliases={CLEAN: name}, allowed_routes=ROUTES)


def ask(key, path="/v1/chat/completions", model=CLEAN):
    mock_reset()
    status, _, text = request("POST", path, key, {"model": model, **BODIES[path]})
    seen = [e["auth"].split()[-1] for e in mock_log() if e["auth"]]
    return status, seen, text


def each():
    for account in ACCOUNTS:
        for path in BODIES:
            status, seen, text = ask("sk-standin-account-" + account, path)
            answered = json.loads(text).get("model") if status == 200 else text[:200]
            show("  %-5s %-22s %s provider got %s answer names %s" % (account, path, status, seen, answered))


def deployments():
    status, body = api("GET", "/model/info")
    return status, {m["model_name"]: (m["model_info"].get("id"), m["model_info"].get("kaw_version"),
                                      m["model_info"].get("db_model")) for m in body["data"]}


phase = sys.argv[1]
if phase == "restarted":
    show("== after a restart")
    each()
    show("  deployments", deployments())
    sys.exit()
if phase == "emptied":
    show("== after the database was emptied")
    show("  old key", ask("sk-standin-account-work")[0], "deployments", deployments())
    api("POST", "/user/new", {"user_id": "x.own", "user_role": "internal_user", "auto_create_key": False})
    for account in ACCOUNTS:
        show("  registered again", account, deploy(account)[0])
        key_for(account, "sk-standin-account-" + account)
    each()
    sys.exit()

show("== two accounts, one model name")
status, body = api("POST", "/user/new", {"user_id": "x.own", "user_role": "internal_user", "auto_create_key": False})
show("  user without max_budget", status, api("GET", "/user/info?user_id=x.own")[1]["user_info"].get("max_budget"))
for account in ACCOUNTS:
    show("  model/new", account, deploy(account)[0])
    key_for(account, "sk-standin-account-" + account)
each()
show("  deployments", deployments())
info = key_info("sk-standin-account-work")
show("  key info", {k: info.get(k) for k in ("models", "aliases", "max_budget", "user_id")})

show("== the other account's name")
show("  work key, home's full name", ask("sk-standin-account-work", model="u/x/home/" + CLEAN)[:2])
status, _, text = request("GET", "/v1/models", "sk-standin-account-work")
show("  /v1/models", status, [m["id"] for m in json.loads(text)["data"]])

show("== the same id again")
status, body, name = deploy("work", secret="sk-second-", version="2")
show("  second /model/new", status, str(body)[:200] if status != 200 else "")
show("  entries named", name, sum(1 for m in api("GET", "/model/info")[1]["data"] if m["model_name"] == name))
status, body = api("POST", "/model/delete", {"id": name.replace("/", "_")})
show("  delete", status, "at once after:", ask("sk-standin-account-work")[:2])
status, body = api("POST", "/model/delete", {"id": name.replace("/", "_")})
show("  delete again", status, str(body)[:200])
show("  new", deploy("work", secret="sk-second-", version="2")[0])
used = {tuple(ask("sk-standin-account-work")[1]) for _ in range(6)}
show("  six calls after delete and new reached the provider with", used)
status, body = api("PATCH", "/model/%s/update" % name.replace("/", "_"),
                   {"litellm_params": {"api_key": "sk-third-work"}, "model_info": {"kaw_version": "3"}})
show("  patch", status, ask("sk-standin-account-work")[:2], deployments()[1].get(name))

show("== key update")
status, body = api("POST", "/key/update", {"key": "sk-standin-account-work", "models": [name, "u/x/work/other"],
                                           "aliases": {CLEAN: name, "other": "u/x/work/other"}})
show("  update", status, "new model", deploy("work", model="other")[0], ask("sk-standin-account-work", model="other")[:2])

show("== prices and budgets")
for label, extra in (("no price", {"input_cost_per_token": None, "output_cost_per_token": None}),
                     ("price 0", {"input_cost_per_token": 0, "output_cost_per_token": 0})):
    model = "custom_openai/never-heard-of-" + label.replace(" ", "-")
    params = {"model": model, "api_base": "http://kaw-llm-mock:8000/v1", "api_key": "sk-made-up", **extra}
    status, _ = api("POST", "/model/new", {"model_name": "p-" + label[-1], "model_info": {"id": "p-" + label[-1]},
                                           "litellm_params": {k: v for k, v in params.items() if v is not None}})
    key = new_key(user_id="x.own", models=["p-" + label[-1]], allowed_routes=ROUTES)
    status, seen, text = ask(key, model="p-" + label[-1])
    show("  unknown model with", label, status, "" if status == 200 else text[:200])
api("POST", "/user/new", {"user_id": "z.own", "user_role": "internal_user", "auto_create_key": False, "max_budget": 0})
key = new_key(user_id="z.own", models=["mock"], allowed_routes=ROUTES)
show("  user with max_budget 0", ask(key, model="mock")[0], api("GET", "/user/info?user_id=z.own")[1]["user_info"].get("max_budget"))
ask("sk-standin-account-home")
# LiteLLM writes spend in batches.
show("  spend of the home key", settled_spend("sk-standin-account-home", quiet=20, limit=90), "of x.own",
     api("GET", "/user/info?user_id=x.own")[1]["user_info"].get("spend"))

show("== errors and cooldown")
for label, extra in (("default", {}), ("cooldown_time 0", {"cooldown_time": 0}), ("num_retries 0", {"num_retries": 0, "cooldown_time": 0})):
    account = "fail" + label[0]
    deploy(account, **extra)
    name = "u/x/%s/%s" % (account, CLEAN)
    key = new_key(user_id="x.own", models=[name], aliases={CLEAN: name}, allowed_routes=ROUTES)
    out = []
    for marker in ("[fail]", "[fail]", "[fail]", "hi"):
        mock_reset()
        status, _, text = request("POST", "/v1/chat/completions", key, {"model": CLEAN, "messages": [{"role": "user", "content": marker}]})
        out.append((status, len(mock_log())))
    show(" ", label, "(status, calls at provider) of three failures and a good call:", out)

show("== test_connection")
base = {"model": "custom_openai/mock", "api_base": "http://kaw-llm-mock:8000/v1", "api_key": "sk-made-up", **PRICE}
for label, params in (("good", base), ("no such path (404)", {**base, "api_base": "http://kaw-llm-mock:8000/x"}),
                      ("unreachable", {**base, "api_base": "http://nowhere.invalid/v1"}),
                      ("anthropic, refused", {"model": "anthropic/claude-opus-5-5", "api_base": "http://kaw-llm-mock:8000", "api_key": "sk-ant-api03-made-up"})):
    status, body = api("POST", "/health/test_connection", {"litellm_params": params, "mode": "chat"})
    result = body.get("result", {}) if isinstance(body, dict) else {}
    show(" ", label, status, body.get("status") if isinstance(body, dict) else "", str(result.get("error") or body)[:160].replace("\n", " "))

show("== where each provider's prefix goes")
for prefix, base_path in (("anthropic", ""), ("openai", "/v1"), ("deepseek", "/v1"), ("openrouter", "/api/v1")):
    name = "w-" + prefix
    api("POST", "/model/new", {"model_name": name, "model_info": {"id": name}, "litellm_params": {
        "model": prefix + "/mock", "api_base": "http://kaw-llm-mock:8000" + base_path, "api_key": "sk-made-up",
        "cooldown_time": 0, **PRICE}})
    for path in BODIES:
        mock_reset()
        request("POST", path, MASTER, {"model": name, **BODIES[path]})
        show("  %-10s %-22s -> %s" % (prefix, path, sorted({e["path"] for e in mock_log()})))
