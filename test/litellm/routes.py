"""The routes of Claude Code and Codex, with a key as the controller makes it: is every call
counted against the key and its user, and do both budgets and the model limit stop it?"""
import sys
import time

from lib import *

# As in internal/controller/keys.go.
KEY_ROUTES = ["/chat/completions", "/v1/chat/completions", "/models", "/v1/models",
              "/v1/messages", "/v1/messages/count_tokens", "/v1/responses"]
# What the mock reports for a call, at the price in routes.yaml.
PRICE = 10000 * 1e-6 + 2000 * 2e-6
RUN = str(int(time.time()))
failed = False


def check(ok, what):
    global failed
    failed |= not ok
    print("ok  " if ok else "FAIL", what)


def user(name, budget):
    api("POST", "/user/new", {"user_id": name, "user_role": "internal_user", "auto_create_key": False,
                              "max_budget": budget})
    return name


def key(owner, budget=1.0):
    return new_key(user_id=owner, models=["mock"], allowed_routes=KEY_ROUTES, max_budget=budget)


def call(k, path, stream=False, model="mock"):
    text = [{"role": "user", "content": "hi"}]
    body = {"/v1/chat/completions": {"messages": text}, "/v1/messages": {"messages": text, "max_tokens": 100},
            "/v1/responses": {"input": "hi"}}[path]
    return request("POST", path, k, {"model": model, "stream": stream, **body})


def counted(k, owner):
    """Waits for the batch writer: the spend of the key and of its user once both show it."""
    for _ in range(60):
        both = spend(k), user_spend(owner)
        if min(both) > 0:
            break
        time.sleep(1)
    return both


def user_spend(name):
    return api("GET", "/user/info?user_id=" + name)[1]["user_info"]["spend"]


ROUTES = ("/v1/chat/completions", "/v1/messages", "/v1/responses")
for path in ROUTES:
    for stream in (False, True):
        owner = user("count-%s-%s-%s" % (RUN, path.rsplit("/", 1)[1], stream), 1.0)
        k = key(owner)
        mock_reset()
        status, _, text = call(k, path, stream)
        spent, of_user = counted(k, owner)
        at_mock = [(e["path"], e["usage_sent"]) for e in mock_log()]
        check(status == 200 and abs(spent - PRICE) < 1e-6 and abs(of_user - spent) < 1e-6,
              "%s stream=%s: %s, key %s, user %s, provider %s %s" % (
                  path, stream, status, spent, of_user, at_mock, "" if status == 200 else text[:200]))

for path in ROUTES:
    name = path.rsplit("/", 1)[1]
    for limit, k in (("key", key(user("kb-%s-%s" % (name, RUN), 5.0), 0.02)),
                     ("user", key(user("ub-%s-%s" % (name, RUN), 0.02), 5.0))):
        seen = []
        for _ in range(4):
            status, _, text = call(k, path)
            seen.append(status)
            if status != 200:
                break
            time.sleep(2)
        check(seen[0] == 200 and seen[-1] != 200 and "udget" in text, "%s budget on %s: %s %s" % (limit, path, seen, text[:120]))
    status, _, text = call(key(user("m-%s" % RUN, 1.0)), path, model="other")
    check(status in (401, 403), "another model on %s: %s" % (path, status))

k = key(user("t-%s" % RUN, 1.0))
status, _, text = request("POST", "/v1/messages/count_tokens", k,
                          {"model": "mock", "messages": [{"role": "user", "content": "hi"}]})
check(status == 200 and "input_tokens" in text and settled_spend(k) == 0, "count_tokens is free: %s %s" % (status, text[:100]))
# The controller's own probe.
status, _, text = request("POST", "/v1/messages", MASTER, {"kaw_probe": True})
check(status == 400 and "kaw_probe" in text and "is not allowed in the request" in text, "the probe: %s %s" % (status, text))
sys.exit(failed)
