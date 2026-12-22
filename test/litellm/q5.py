"""Q5/Q6: the key's value and fields, deletion, raising a used-up budget, a budget across one user's keys."""
import secrets
import time

from lib import *

value = "sk-" + secrets.token_urlsafe(32)
fields = {"key": value, "user_id": "alice", "metadata": {"workspace": "ns/x"}, "key_alias": "ns-x-%d" % time.time()}
print("== Q5 caller-chosen value")
status, body = api("POST", "/key/generate", fields)
print("generate:", status, "returned value is ours:", body.get("key") == value)
print("registering the same value again:", api("POST", "/key/generate", fields))
print("same value, other alias:", api("POST", "/key/generate", {**fields, "key_alias": "other-%d" % time.time()})[0])
print("value without sk- prefix:", api("POST", "/key/generate", {"key": "placeholder-" + secrets.token_hex(16)}))
print("short value sk-a:", api("POST", "/key/generate", {"key": "sk-a"})[0])
print("team_id of a team that doesn't exist:", api("POST", "/key/generate", {"team_id": "nope"}))
print("team:", api("POST", "/team/new", {"team_id": "team-a"})[0])
team_key = new_key(team_id="team-a", user_id="alice", metadata={"workspace": "ns/t"})
for name, k in (("own value", value), ("team key", team_key)):
    info = key_info(k)
    print(name, {f: info.get(f) for f in ("user_id", "team_id", "metadata", "key_alias")})

cost = float(chat(value, "ok")[1]["x-litellm-response-cost"])
settled_spend(value, quiet=15)
print("\n== Q5 raising the budget of a used-up key")
api("POST", "/key/update", {"key": value, "max_budget": cost / 2})
print("used up:", chat(value, "ok")[0])
start = time.time()
print("update:", api("POST", "/key/update", {"key": value, "max_budget": 100 * cost})[0])
status = chat(value, "ok")[0]
while status != 200 and time.time() - start < 120:
    time.sleep(1)
    status = chat(value, "ok")[0]
print("next call: %s after %.1f s" % (status, time.time() - start))
print("lower it again:", api("POST", "/key/update", {"key": value, "max_budget": cost / 2})[0],
      "call right after:", chat(value, "ok")[0])

time.sleep(15)
print("\n== Q5 delete")
print("delete:", api("POST", "/key/delete", {"keys": [value]})[0])
print("call with it:", chat(value, "ok")[0])
print("/key/info:", api("GET", "/key/info?key=" + value)[0])
status, logs = api("GET", "/spend/logs?api_key=" + value)
print("spend logs still there:", status, len(logs) if isinstance(logs, list) else logs)
print("user spend:", api("GET", "/user/info?user_id=alice")[1].get("user_info", {}).get("spend"))
status, body = api("POST", "/key/generate", fields)
print("register the deleted value again:", status, body if status != 200 else "spend=%s" % spend(value))
print("delete twice:", api("POST", "/key/delete", {"keys": [value]})[0], api("POST", "/key/delete", {"keys": [value]}))

print("\n== Q6 one budget across the keys of a user")
for label, team in (("personal keys", None), ("team keys", "team-a")):
    user = "bob-" + label.split()[0]
    status, body = api("POST", "/user/new", {"user_id": user, "max_budget": 2.5 * cost, "auto_create_key": False})
    print("\n/user/new %s: %s" % (label, status))
    keys = [new_key(user_id=user, **({"team_id": team} if team else {})) for _ in range(2)]
    codes = []
    for i in range(8):
        codes.append(chat(keys[i % 2], "ok")[0])
        time.sleep(1)
    print("calls alternating between two keys (budget = 2.5 calls):", codes)
    print("refusal:", chat(keys[0], "ok")[2][:300])
    time.sleep(15)
    print("user spend:", api("GET", "/user/info?user_id=" + user)[1].get("user_info", {}).get("spend"),
          "key spends:", [spend(k) for k in keys])
    if not team:
        print("a new, third key of the used-up user:", chat(new_key(user_id=user), "ok")[0])
        print("raise the user budget:", api("POST", "/user/update", {"user_id": user, "max_budget": 100 * cost})[0],
              "next call:", chat(keys[0], "ok")[0])

print("\n== user budget for a key whose user was never created")
k = new_key(user_id="ghost")
print(chat(k, "ok")[0], api("GET", "/user/info?user_id=ghost")[0])
