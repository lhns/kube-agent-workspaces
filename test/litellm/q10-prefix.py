"""Question 10c: which prefix serves all three formats from a server with chat completions only."""
import time

from lib import *

for prefix in ("custom_openai", "openai", "hosted_vllm", "litellm_proxy", "deepseek", "openai_like", "lm_studio",
               "openrouter"):
    name = "p-%s-%d" % (prefix, time.time())
    status, body = api("POST", "/model/new", {"model_name": name, "litellm_params": {
        "model": prefix + "/mock", "api_base": "http://kaw-llm-mock:8000/v1", "api_key": "sk-mock-upstream",
        "input_cost_per_token": 0.000001, "output_cost_per_token": 0.000002}})
    if status != 200:
        print(prefix, "model/new", status, str(body)[:200])
        continue
    msg = [{"role": "user", "content": "hi"}]
    for path, extra in (("/v1/chat/completions", {"messages": msg}),
                        ("/v1/messages", {"messages": msg, "max_tokens": 50}), ("/v1/responses", {"input": "hi"})):
        for stream in (False, True):
            mock_reset()
            status, _, text = request("POST", path, MASTER, {"model": name, "stream": stream, **extra})
            paths = [e["path"] for e in mock_log()]
            good = status == 200 and ("mock" in text or "word0" in text)
            print("%-14s %-22s stream=%-5s %s at provider=%s %s" % (
                prefix, path, stream, status, paths, "" if good else text[:160]))
