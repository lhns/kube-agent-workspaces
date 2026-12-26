"""find.py TOKEN... < answer: fails if the answer holds one of the tokens, as it is or in Base64
at any offset."""
import base64
import binascii
import re
import sys

data = sys.stdin.buffer.read()
texts = [data]
for run in re.findall(rb"[A-Za-z0-9+/_-]{12,}", data):
    for skip in range(4):
        part = run[skip:].replace(b"-", b"+").replace(b"_", b"/")
        # One character over a group of four says nothing; the rest is padded, as it came.
        part = part[: len(part) - (len(part) % 4 == 1)]
        try:
            texts.append(base64.b64decode(part + b"=" * (-len(part) % 4)))
        except binascii.Error:
            pass
if any(token.encode() in text for token in sys.argv[1:] for text in texts):
    print("THE TOKEN IS IN THE ANSWER")
    sys.exit(1)
