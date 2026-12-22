"""Q2: in-flight calls hold part of the budget. How many parallel calls pass with room to spare?"""
import collections
import threading

from lib import *

COST = 0.006732  # one call, off-peak; peak hours double it


def burst(key, n, extra):
    result = []

    def one():
        status, _, text = chat(key, "[slow]", stream=True, extra=extra, timeout=120)
        result.append((status, text))
    threads = [threading.Thread(target=one) for _ in range(n)]
    for t in threads:
        t.start()
    for t in threads:
        t.join()
    return result


for budget, n, extra in ((0.2, 10, {}), (1.0, 20, {}), (2.0, 20, {}), (0.2, 10, {"max_tokens": 500}),
                         (0.2, 10, {"max_tokens": 200000})):
    key = new_key(max_budget=budget)
    result = burst(key, n, extra)
    refused = [t for s, t in result if s != 200]
    print("budget $%.2f = %3.0f calls, %d parallel, %s: statuses %s; spend %.6f" % (
        budget, budget / COST, n, extra or "no max_tokens", dict(collections.Counter(s for s, _ in result)),
        settled_spend(key, quiet=15)))
    if refused:
        print("   refusal:", refused[0][:260])
