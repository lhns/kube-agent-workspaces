"""Q9: what the routes that named an unlisted model or another user actually show."""
import json
import time

from lib import *

tag = "%d" % time.time()
api("POST", "/user/new", {"user_id": "erin-" + tag, "user_email": "erin-%s@example.test" % tag, "auto_create_key": False})
keys = {"default key": new_key(user_id="frank-" + tag, models=[MODEL]),
        "key_type llm_api": new_key(user_id="frank-" + tag, models=[MODEL], key_type="llm_api"), "no key": None}
for label, key in keys.items():
    print("==", label)
    for path in ("/v2/model/info", "/user/filter/ui", "/user/filter/ui?user_email=erin", "/public/litellm_model_cost_map"):
        status, _, text = request("GET", path, key)
        if status != 200:
            print(" ", path, status)
        elif "cost_map" in path:
            entry = json.loads(text).get("kaw-unpriced")
            print(" ", path, status, "%d entries; kaw-unpriced: %s" % (len(json.loads(text)), str(entry)[:200]))
        elif "model/info" in path:
            print(" ", path, status, [(m["model_name"], m["litellm_params"].get("api_base")) for m in json.loads(text)["data"]])
        else:
            print(" ", path, status, "erin's id and email shown:", "erin-" + tag in text and "@example.test" in text, text[:150])
