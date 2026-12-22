import sys

from lib import *

if sys.argv[1] == "prepare":
    cost = float(chat(new_key(), "ok")[1]["x-litellm-response-cost"])
    key = new_key(max_budget=2.5 * cost)
    for _ in range(3):
        assert chat(key, "ok")[0] == 200
    print(key)
else:
    key = sys.argv[2]
    info = key_info(key)
    print("spend in the database: %.10f of budget %.10f" % (info["spend"], info["max_budget"]))
    print("statuses of 4 more calls:", [chat(key, "ok")[0] for _ in range(4)])
    print("spend afterwards: %.10f" % settled_spend(key, quiet=15))
