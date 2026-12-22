"""Q9: can request fields make a call uncounted? Each on its own key with a budget below one call."""
import time

from lib import *

keys = {}
for label, extra in (("control", {}), ("custom_llm_provider=openai", {"custom_llm_provider": "openai"}),
                     ("api_key=own", {"api_key": "sk-mine"}),
                     ("model_info price 0", {"model_info": {"input_cost_per_token": 0, "output_cost_per_token": 0}}),
                     ("base_model", {"base_model": "gpt-unknown"}), ("litellm_provider", {"litellm_provider": "openai"})):
    for stream in (False, True):
        key = new_key(max_budget=0.001)
        status, headers, text = chat(key, "ok", stream=stream, extra=extra)
        keys[label + (" stream" if stream else "")] = (key, status, headers.get("x-litellm-response-cost"), extra)
time.sleep(60)
for label, (key, status, cost, extra) in keys.items():
    again = [chat(key, "ok", extra=extra)[0] for _ in range(2)]
    print("%-36s %s cost-header=%s counted after 60 s=%.6f; two more calls: %s" % (label, status, cost, spend(key), again))
