"""Q7: is a call that passed during a short outage counted later, without a restart of the proxy?"""
import sys
import time

from lib import *

if sys.argv[1] == "prepare":
    key = new_key()
    chat(key, "ok")
    time.sleep(20)
    print(key)
elif sys.argv[1] == "down":
    print("call during the outage:", chat(sys.argv[2], "ok", timeout=90)[0])
    time.sleep(20)
else:
    start = time.time()
    while api("GET", "/key/info?key=" + sys.argv[2])[0] != 200 and time.time() - start < 300:
        time.sleep(2)
    print("/key/info answers again after %.0f s" % (time.time() - start))
    for wait in (30, 150):
        time.sleep(wait)
        print("after %d s more: counted %.6f (two calls would be %.6f)" % (wait, spend(sys.argv[2]), 2 * 0.006732))
