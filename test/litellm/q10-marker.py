"""Question 10f: a word of a prompt, after success and errors on each route. q10.sh then looks
for it in the database and the log."""
from lib import *

WORD = "quetzalcoatl7731"
key = new_key(models=["mock"], allowed_routes=["/v1/chat/completions", "/v1/messages", "/v1/responses"])
for path, body in (("/v1/chat/completions", "messages"), ("/v1/messages", "messages"), ("/v1/responses", "input")):
    for marker in ("", "[fail]", "[echo]"):
        for stream in (False, True):
            text = "%s %s %s" % (marker, WORD, path)
            payload = {"model": "mock", "stream": stream, body: [{"role": "user", "content": text}]}
            if path == "/v1/messages":
                payload["max_tokens"] = 50
            status, _, answer = request("POST", path, key, payload)
            print(path, marker or "ok", "stream=%s" % stream, status, "answer quotes it" if WORD in answer else "")
    # Refused by the filter and by LiteLLM's model check.
    print(request("POST", path, key, {"model": "mock", "hidden": WORD, body: WORD})[0],
          request("POST", path, key, {"model": "other", body: [{"role": "user", "content": WORD}]})[0])
