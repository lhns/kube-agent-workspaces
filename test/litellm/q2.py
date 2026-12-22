"""Q2/Q3: how far does spend go over a key's budget, and what does the refused client get?"""
import collections
import threading
import time

from lib import *

PRICE = 0.0  # one call of the mock, measured below


def calls_until_refused(key, gap=0.0, limit=30, **kw):
    ok = 0
    for _ in range(limit):
        status, headers, text = chat(key, "ok", **kw)
        if status != 200:
            return ok, status, headers, text
        ok += 1
        time.sleep(gap)
    return ok, 200, {}, ""


print("== how long until spend shows up in /key/info")
key = new_key()
mock_reset()
status, headers, _ = chat(key, "ok")
PRICE = float(headers["x-litellm-response-cost"])
start = time.time()
while not spend(key) and time.time() - start < 90:
    time.sleep(0.5)
print("one call costs %.10f, visible after %.1f s" % (PRICE, time.time() - start))

budget = 2.5 * PRICE
print("\nbudget = 2.5 calls = %.10f; an exact limit would allow 3 calls, the third crossing it" % budget)
for name, gap, kw in (("sequential, back to back", 0, {}), ("sequential, 2 s apart", 2, {}),
                      ("sequential streams", 0, {"stream": True})):
    key = new_key(max_budget=budget)
    mock_reset()
    ok, status, headers, text = calls_until_refused(key, gap, **kw)
    print("%s: %d calls passed, %d reached the provider; spend %.10f = %.2f x budget" % (
        name, ok, len(mock_log()), settled_spend(key, quiet=15), spend(key) / budget))
    refused = (status, headers, text)

print("\n== what the client gets (stream or not)")
print("status", refused[0])
print("headers", {k: v for k, v in refused[1].items() if k.startswith(("retry", "x-should", "content-type", "x-litellm-key"))})
print("body", refused[2])
status, headers, text = chat(key, "ok")
print("not streamed: status", status, text[:400])


def burst(key, n, marker="[slow]"):
    result = []
    threads = [threading.Thread(target=lambda: result.append(chat(key, marker, stream=True, timeout=120)[0]))
               for _ in range(n)]
    for t in threads:
        t.start()
    for t in threads:
        t.join()
    return collections.Counter(result)


for n in (10, 30):
    for label, factor in (("2.5 calls", 2.5), ("0.5 calls", 0.5)):
        key = new_key(max_budget=factor * PRICE)
        mock_reset()
        codes = burst(key, n)
        total = settled_spend(key, quiet=15)
        print("\n== %d parallel streams, budget %s: statuses %s, %d reached the provider, spend = %.2f x budget" % (
            n, label, dict(codes), len(mock_log()), total / (factor * PRICE)))
        print("   next call afterwards:", chat(key, "ok")[0])

print("\n== budget_duration=30s")
key = new_key(max_budget=0.5 * PRICE, budget_duration="30s")
start = time.time()
first = chat(key, "ok")[0]
second = chat(key, "ok")[0]
print("first", first, "second", second, "budget_reset_at", key_info(key).get("budget_reset_at"))
while time.time() - start < 700:
    time.sleep(5)
    if chat(key, "ok")[0] == 200:
        print("accepted again after %.0f s" % (time.time() - start))
        break
else:
    print("still refused after 700 s")
