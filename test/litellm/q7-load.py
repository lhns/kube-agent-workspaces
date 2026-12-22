"""Q7: 20 parallel streams, again and again, for 60 seconds."""
import collections
import threading
import time

from lib import *

key, result, end = new_key(), collections.Counter(), time.time() + 60


def loop():
    while time.time() < end:
        result[chat(key, "[slow]", stream=True, timeout=120)[0]] += 1


threads = [threading.Thread(target=loop) for _ in range(20)]
for t in threads:
    t.start()
for t in threads:
    t.join()
print("calls during the load, by status:", dict(result))
