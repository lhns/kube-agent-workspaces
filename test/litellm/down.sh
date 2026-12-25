#!/usr/bin/env bash
# Removes exactly what up.sh and the tests create.
. "$(dirname "$0")/lib.sh"
for c in proxy db mock canary client harness sniff; do docker rm -f -v "$PREFIX-$c" >/dev/null 2>&1; done
docker rm -f -v "$PREFIX-anthropic" >/dev/null 2>&1
for n in $PREFIX-net $PREFIX-internal; do docker network rm "$n" >/dev/null 2>&1; done
true
