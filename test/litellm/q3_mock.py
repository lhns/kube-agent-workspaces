"""What reached the provider during one harness run."""
import sys

from lib import *

if sys.argv[1] == "reset":
    mock_reset()
else:
    for e in mock_log():
        print({f: e[f] for f in ("stream", "max_tokens", "max_completion_tokens", "tools")})
