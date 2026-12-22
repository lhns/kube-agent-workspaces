"""Q5: registering a value that is already a key, and what /key/info says after deleting."""
import secrets
import time

from lib import *

value = "sk-" + secrets.token_urlsafe(32)


def show(label):
    i = key_info(value)
    print(label, {f: i.get(f) for f in ("spend", "max_budget", "user_id", "metadata", "status", "deleted_at")})


new_key(key=value, max_budget=1.0, user_id="alice", metadata={"n": 1})
chat(value, "ok")
time.sleep(12)
show("first registration, one call:      ")
status, body = api("POST", "/key/generate", {"key": value, "max_budget": 5.0, "user_id": "mallory",
                                             "metadata": {"n": 2}})
print("second registration of the value:  ", status, str(body)[:200])
show("after it:                          ")
print("same without any field:", api("POST", "/key/generate", {"key": value})[0])
show("after it:                          ")
api("POST", "/key/delete", {"keys": [value]})
show("/key/info after /key/delete:       ")
print("call:", chat(value, "ok")[0])
print("list:", api("GET", "/key/list?user_id=alice&return_full_object=true")[1].get("total_count"))
