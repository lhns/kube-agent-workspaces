"""Q5: does deleting a key give the user's budget back?"""
import time

from lib import *

user = "dora-%d" % time.time()
cost = float(chat(new_key(), "ok")[1]["x-litellm-response-cost"])
api("POST", "/user/new", {"user_id": user, "max_budget": 0.5 * cost, "auto_create_key": False})


def user_spend():
    return api("GET", "/user/info?user_id=" + user)[1]["user_info"]["spend"]


first = new_key(user_id=user)
print("one call:", chat(first, "ok")[0])
time.sleep(30)
print("user spend %.6f of budget %.6f" % (user_spend(), 0.5 * cost))
print("used up:", chat(first, "ok")[0])
print("delete the key:", api("POST", "/key/delete", {"keys": [first]})[0])
time.sleep(15)
print("user spend afterwards %.6f" % user_spend())
second = new_key(user_id=user)
status, _, text = chat(second, "ok")
print("call with a new key of the user:", status, text[:200])
