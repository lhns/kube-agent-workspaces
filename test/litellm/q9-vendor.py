from lib import *

key = new_key(models=[MODEL])
for extra in ({}, {"custom_llm_provider": "openai"}):
    mock_reset()
    mock_reset("kaw-llm-canary")
    status = chat(key, "ok", extra=extra)[0]
    print(extra, status, "\n   DeepSeek got:", [e["auth"] for e in mock_log()],
          "\n   OpenAI got:  ", [(e["auth"], e["path"], e["model"]) for e in mock_log("kaw-llm-canary")])
