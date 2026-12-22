"""Q9, the surprises: keys minted by a workspace key, what the spend routes show, and how to close both."""
import json
import time

from lib import *

tag = "%d" % time.time()
alice, carol = "alice-" + tag, "carol-" + tag
for user in (alice, carol):
    api("POST", "/user/new", {"user_id": user, "user_role": "internal_user", "auto_create_key": False})
other = new_key(user_id=carol, models=[MODEL], key_alias="carol-" + tag)
chat(other, "ok")
time.sleep(12)


def workspace_key(**more):
    return new_key(user_id=alice, models=[MODEL], max_budget=1.0, **more)


key = workspace_key()
chat(key, "ok")
status, minted = api("POST", "/key/generate", {}, key=key)
print("key minted by the workspace key:", status, {f: minted.get(f) for f in ("user_id", "models", "max_budget")})
print("  unpriced model with it:", chat(minted["key"], "ok", model="kaw-unpriced")[0])
print("  priced model with it:", chat(minted["key"], "ok")[0])
print("minted with another user_id:", api("POST", "/key/generate", {"user_id": carol}, key=key)[0])
print("mint with a named model the parent lacks:", api("POST", "/key/generate", {"models": ["kaw-unpriced"]}, key=key)[0])
print("delete a sibling key of the same user:", api("POST", "/key/delete", {"keys": [workspace_key()]}, key=key)[0])
time.sleep(15)

print("\nwhat the spend routes show of another user (%s):" % carol)
for path in ("/spend/keys", "/spend/users", "/spend/logs", "/user/daily/activity?start_date=2026-01-01&end_date=2027-01-01",
             "/key/list?return_full_object=true"):
    status, _, text = request("GET", path, key)
    print("  %-70s %s mentions carol: %s" % (path, status, carol in text))

mock_reset()
status, _, text = request("GET", "/health", key, timeout=60)
print("\n/health with a workspace key: %s; calls it made to the provider: %d" % (status, len(mock_log())))
info = json.loads(request("GET", "/model/info", key)[2])["data"][0]
print("/model/info shows api_base:", info["litellm_params"].get("api_base"), "api_key:", info["litellm_params"].get("api_key"))

print("\n== extra request fields that were accepted")
key = new_key()
for extra in ({"custom_llm_provider": "openai"}, {"api_key": "sk-mine"}, {"model_info": {"input_cost_per_token": 0}},
              {"metadata": {"spend": 0}}):
    k = new_key()
    mock_reset()
    status = chat(k, "ok", extra=extra)[0]
    e = mock_log()
    time.sleep(12)
    print(extra, status, "provider got model=%s auth=%s; counted %.6f" % (
        e and e[0]["model"], e and e[0]["auth"], spend(k)))

for label, more in (("allowed_routes=[llm_api_routes]", {"allowed_routes": ["llm_api_routes"]}),
                    ("key_type=llm_api", {"key_type": "llm_api"}),
                    ("allowed_routes=[chat, models]", {"allowed_routes": ["/v1/chat/completions", "/chat/completions",
                                                                           "/v1/models"]})):
    print("\n== workspace key with " + label)
    status, body = api("POST", "/key/generate", {"user_id": alice, "models": [MODEL], **more})
    if status != 200:
        print(status, str(body)[:300])
        continue
    k = body["key"]
    print("  chat:", chat(k, "ok")[0])
    for method, path in (("POST", "/key/generate"), ("POST", "/key/delete"), ("POST", "/key/update"),
                         ("GET", "/v1/models"), ("GET", "/model/info"), ("GET", "/key/info"), ("GET", "/key/list"),
                         ("GET", "/user/info"), ("GET", "/spend/logs"), ("GET", "/spend/keys"), ("GET", "/spend/users"),
                         ("GET", "/health"), ("POST", "/utils/transform_request")):
        status, _, text = request(method, path, k, {} if method == "POST" else None, timeout=60)
        print("  %-5s %-26s %s" % (method, path, status))
