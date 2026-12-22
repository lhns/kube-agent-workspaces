"""Q7: what passes while Postgres is down. Phases: prepare, down, after."""
import json
import sys
import time

from lib import *


def call(key):
    start = time.time()
    status, _, text = chat(key, "ok", timeout=90)
    return "%s (%.1f s)%s" % (status, time.time() - start, "" if status == 200 else " " + text[:130])


if sys.argv[1] == "prepare":
    cost = float(chat(new_key(), "ok")[1]["x-litellm-response-cost"])
    keys = {"warm": new_key(), "cold": new_key(), "used-up": new_key(max_budget=cost / 2)}
    chat(keys["warm"], "ok")
    chat(keys["used-up"], "ok")
    time.sleep(15)
    print(json.dumps(keys))
else:
    keys = json.loads(sys.argv[2])
    if sys.argv[1] == "down":
        for wait in (0, 90):
            time.sleep(wait)
            print("-- %d s later" % wait if wait else "-- right after the stop")
            for name, key in keys.items():
                print("  %-8s %s" % (name, call(key)))
            print("  %-8s %s" % ("invalid", call("sk-not-a-key-at-all-000")))
            print("  readiness", request("GET", "/health/readiness", None, timeout=30)[::2])
    else:
        start = time.time()
        while api("GET", "/key/info?key=" + keys["warm"])[0] != 200 and time.time() - start < 300:
            time.sleep(2)
        print("  /key/info answers again after %.0f s; a call with the warm key: %s" % (
            time.time() - start, call(keys["warm"])))
        time.sleep(30)
        for name, key in keys.items():
            i = key_info(key)
            print("  %-8s counted spend %s" % (name, i.get("spend", i)))
