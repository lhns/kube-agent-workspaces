"""Q4: a model LiteLLM has no price for. Argument: a label for the config the proxy runs with."""
import sys
import time

from lib import *

print("==", sys.argv[1])
cost = float(chat(new_key(), "ok")[1]["x-litellm-response-cost"])
key = new_key(max_budget=cost / 2)
status, headers, text = chat(key, "ok", model="kaw-unpriced")
print("unpriced call: %s cost-header=%s %s" % (status, headers.get("x-litellm-response-cost"),
                                               text[:300] if status != 200 else ""))
print("stream:", chat(key, "ok", model="kaw-unpriced", stream=True)[0])
print("key spend: %.10f of budget %.10f" % (settled_spend(key, quiet=30), cost / 2))
print("priced calls until the key is used up:", [chat(key, "ok")[0] for _ in range(2)])
print("unpriced call with the used-up key:", chat(key, "ok", model="kaw-unpriced")[0])
key = new_key(max_budget=cost / 2)
codes = []
for _ in range(2):
    codes.append(chat(key, "ok", extra={"custom_llm_provider": "openai"})[0])
    time.sleep(12)
print('request field custom_llm_provider="openai" (Q9): statuses %s, counted %.6f' % (codes, spend(key)))
