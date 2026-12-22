"""A key for one harness run. "used-up" spends its budget with one call first."""
import sys
import time

from lib import *

if sys.argv[1] == "left":
    print(new_key(max_budget=100.0))
else:
    key = new_key(max_budget=1e-6)
    assert chat(key)[0] == 200
    while chat(key)[0] == 200:
        time.sleep(1)
    time.sleep(15)
    print(key)
