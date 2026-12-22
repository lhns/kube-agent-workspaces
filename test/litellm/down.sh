#!/usr/bin/env bash
# Removes exactly what up.sh and the tests create.
. "$(dirname "$0")/lib.sh"
for c in proxy db mock canary client harness sniff; do docker rm -f -v "kaw-llm-$c" >/dev/null 2>&1; done
for n in kaw-llm-net kaw-llm-internal; do docker network rm "$n" >/dev/null 2>&1; done
true
