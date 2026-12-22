import sys

from lib import *

status, logs = api("GET", "/spend/logs?api_key=" + sys.argv[1])
rows = [(r["status"], r["prompt_tokens"], r["completion_tokens"], round(r["spend"], 6)) for r in logs]
print("-- key spend %.6f; spend log rows (status, in, out, spend): %s" % (spend(sys.argv[1]), rows))
