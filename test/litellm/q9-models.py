"""Q9: does any route that answers a workspace key name a model outside its list, or another user's data?"""
import json
import time

from lib import *

tag = "%d" % time.time()
for user in ("alice-" + tag, "carol-" + tag):
    api("POST", "/user/new", {"user_id": user, "user_role": "internal_user", "auto_create_key": False})
other = new_key(user_id="carol-" + tag, models=[MODEL], key_alias="carol-" + tag)
chat(other, "ok")
time.sleep(30)
for label, more in (("default key", {}), ("key_type llm_api", {"key_type": "llm_api"})):
    key = new_key(user_id="alice-" + tag, models=[MODEL], max_budget=1.0, **more)
    print("==", label)
    status, routes = api("GET", "/routes", key=key)
    paths = {r["path"] for r in api("GET", "/routes")[1]["routes"] if "GET" in (r.get("methods") or []) and "{" not in r["path"]}
    paths |= {"/v1/model/info", "/model_group/info", "/public/model_hub"}
    answered, unpriced, carol = [], [], []
    for path in sorted(paths):
        status, _, text = request("GET", path, key, timeout=15)
        if status == 200:
            answered.append(path)
            if "kaw-unpriced" in text:
                unpriced.append(path)
            if "carol-" + tag in text:
                carol.append(path)
    status, _, text = request("POST", "/utils/transform_request", key, {"call_type": "completion", "request_body": {
        "model": "kaw-unpriced", "messages": []}})
    print("GET routes tried: %d, answered 200: %s" % (len(paths), " ".join(answered)))
    print("name the unlisted model:", unpriced)
    print("name the other user:", carol)
    print("POST /utils/transform_request for the unlisted model:", status, text[:200])
