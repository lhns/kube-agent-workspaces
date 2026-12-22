"""Helpers for the probes. They run in the client container, next to LiteLLM and the mock."""
import http.client
import json
import time

PROXY = ("kaw-llm-proxy", 4000)
MASTER = "sk-throwaway-master"
MODEL = "deepseek/deepseek-v4-pro"


def request(method, path, key=MASTER, body=None, host=PROXY, timeout=60, headers=None):
    """Returns (status, headers, text). A broken connection gives status 0."""
    conn = http.client.HTTPConnection(*host, timeout=timeout)
    h = {"Content-Type": "application/json", **(headers or {})}
    if key:
        h["Authorization"] = "Bearer " + key
    try:
        conn.request(method, path, None if body is None else json.dumps(body), h)
        r = conn.getresponse()
        return r.status, {k.lower(): v for k, v in r.getheaders()}, r.read().decode(errors="replace")
    except (OSError, http.client.HTTPException) as e:
        return 0, {}, "%s: %s" % (type(e).__name__, e)
    finally:
        conn.close()


def api(method, path, body=None, key=MASTER):
    status, _, text = request(method, path, key, body)
    try:
        return status, json.loads(text)
    except ValueError:
        return status, text


def new_key(**fields):
    status, body = api("POST", "/key/generate", fields)
    assert status == 200, (status, body)
    return body["key"]


def chat(key, marker="hi", model=MODEL, stream=False, include_usage=False, extra=None, timeout=60):
    body = {"model": model, "messages": [{"role": "user", "content": marker}], "stream": stream, **(extra or {})}
    if include_usage:
        body["stream_options"] = {"include_usage": True}
    return request("POST", "/v1/chat/completions", key, body, timeout=timeout)


def open_stream(key, marker, lines=2, model=MODEL, timeout=60):
    """Starts a stream, reads the first events and returns the connection still open."""
    conn = http.client.HTTPConnection(*PROXY, timeout=timeout)
    conn.request("POST", "/v1/chat/completions", json.dumps(
        {"model": model, "messages": [{"role": "user", "content": marker}], "stream": True}),
        {"Content-Type": "application/json", "Authorization": "Bearer " + key})
    r = conn.getresponse()
    seen = 0
    while seen < lines:
        seen += r.readline().startswith(b"data:")
    return conn, r


def key_info(key):
    status, body = api("GET", "/key/info?key=" + key)
    return body["info"] if status == 200 else {"status": status, "body": body}


def spend(key):
    return key_info(key).get("spend")


def settled_spend(key, quiet=4, limit=60):
    """Spend once it hasn't changed for `quiet` seconds, at least that long after the call."""
    start = changed = time.time()
    last = spend(key)
    while time.time() - start < limit:
        time.sleep(0.5)
        now = spend(key)
        if now != last:
            last, changed = now, time.time()
        if time.time() - changed >= quiet:
            break
    return last


def mock_log(host="kaw-llm-mock"):
    return json.loads(request("GET", "/_log", None, host=(host, 8000))[2])


def mock_reset(host="kaw-llm-mock"):
    request("POST", "/_reset", None, host=(host, 8000))
