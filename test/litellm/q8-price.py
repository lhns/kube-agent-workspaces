import json

from lib import *

info = json.loads(request("GET", "/model/info")[2])["data"]
m = next(m["model_info"] for m in info if m["model_name"] == MODEL)
status, headers, _ = chat(new_key(), "ok")
print("price in/cached/out:", m["input_cost_per_token"], m["cache_read_input_token_cost"], m["output_cost_per_token"],
      "| call:", status, "cost", headers.get("x-litellm-response-cost"))
