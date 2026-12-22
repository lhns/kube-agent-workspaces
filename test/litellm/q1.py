"""Q1: is spend counted, and is it tokens x price?"""
import json
import time

from lib import *

status, info = api("GET", "/model/info")
price = next(m["model_info"] for m in info["data"] if m["model_name"] == MODEL)
PRICES = {k: price.get(k) for k in ("input_cost_per_token", "cache_read_input_token_cost",
                                    "output_cost_per_token", "output_cost_per_reasoning_token")}
# DeepSeek is cheaper off-peak, and LiteLLM follows that. /model/info only shows the peak price.
OFF_PEAK = {"input_cost_per_token": 6.6e-07, "cache_read_input_token_cost": 2.2e-08, "output_cost_per_token": 1.98e-06}


def one_call(p):
    """4000 uncached + 6000 cached tokens in, 2000 out, 500 of them reasoning."""
    return (4000 * p["input_cost_per_token"] + 6000 * p["cache_read_input_token_cost"]
            + 2000 * p["output_cost_per_token"])


utc = time.gmtime()
off_peak = utc.tm_wday > 4 or utc.tm_hour not in (1, 2, 3, 6, 7, 8, 9)
EXPECTED = one_call(OFF_PEAK if off_peak else PRICES)
print("price per token in /model/info:", PRICES)
print("expected for one call: peak %.10f, off-peak %.10f; now (%s UTC) %.10f" % (
    one_call(PRICES), one_call(OFF_PEAK), time.strftime("%a %H:%M", utc), EXPECTED))


def disconnect(key):
    conn, _ = open_stream(key, "[slow]")
    conn.close()
    return "client closed after 2 events"


def disconnect_long(key):
    """The estimate LiteLLM makes then, for a prompt of 5000 words."""
    conn, _ = open_stream(key, "word " * 5000 + "[slow]")
    conn.close()
    return "client closed after 2 events, prompt of 5000 words"


def stall(key):
    conn, r = open_stream(key, "[stall]", timeout=10)
    try:
        r.read()
        return "stream ended"
    except OSError:
        conn.close()
        return "client gave up after 10 s"


def call(marker, **kw):
    def run(key):
        status, headers, text = chat(key, marker, **kw)
        usage = None
        for line in text.splitlines():
            line = line.removeprefix("data: ")
            if line.startswith("{"):
                usage = json.loads(line).get("usage") or usage
        tail = text.strip()[-300:] if status != 200 or "error" in text else ""
        return "HTTP %s cost-header=%s usage=%s %s" % (
            status, headers.get("x-litellm-response-cost"),
            usage and {k: usage[k] for k in ("prompt_tokens", "completion_tokens")}, tail)
    return run


CASES = {
    "non-stream": call("ok"),
    "stream include_usage": call("ok", stream=True, include_usage=True),
    "stream, no include_usage": call("ok", stream=True),
    "stream, client disconnects": disconnect,
    "stream, client disconnects, long": disconnect_long,
    "non-stream, client disconnects": call("[slow]", timeout=1),
    "non-stream, no upstream usage": call("[nousage]"),
    "stream, no upstream usage": call("[nousage]", stream=True, include_usage=True),
    "stream, upstream fails mid-way": call("[midfail]", stream=True, include_usage=True),
    "stream, upstream stalls": stall,
    "upstream HTTP 500": call("[fail]"),
}
mock_reset()
keys = {}
for name, run in CASES.items():
    keys[name] = new_key(key_alias="q1 %s %d" % (name, time.time()))
    before = len(mock_log())
    result = run(keys[name])
    if "disconnects" in name:
        time.sleep(7)  # let the mock finish or notice the close
    sent = mock_log()[before:]
    print("\n== %s\n   client: %s" % (name, result))
    for e in sent:
        print("   mock:   stream=%s stream_options=%s chunks=%s usage_sent=%s peer_closed=%s done=%s" % (
            e["stream"], e["stream_options"], e["chunks_sent"], e["usage_sent"], e["peer_closed"], e["done"]))

print("\nwaiting 75 s for the spend to be written")
time.sleep(75)
for name, key in keys.items():
    status, logs = api("GET", "/spend/logs?api_key=" + key)
    rows = [(r.get("status"), r.get("prompt_tokens"), r.get("completion_tokens"), r.get("spend"))
            for r in logs] if isinstance(logs, list) else logs
    s = spend(key)
    print("%-32s key spend=%.10f (%3.0f%% of expected) log rows(status, in, out, spend)=%s" % (
        name, s, 100 * s / EXPECTED, rows))
