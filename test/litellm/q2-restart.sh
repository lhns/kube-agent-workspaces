#!/usr/bin/env bash
# Q2: is a used-up budget still used up after a restart, also a hard one right after the last call?
. "$(dirname "$0")/lib.sh"
for how in restart kill; do
  KEY=$(probe restart.py prepare)
  echo "== docker $how right after three calls with a budget of 2.5 calls"
  if [ $how = restart ]; then docker restart kaw-llm-proxy >/dev/null; else docker kill kaw-llm-proxy >/dev/null; docker start kaw-llm-proxy >/dev/null; fi
  wait_proxy
  probe restart.py check "$KEY"
done
