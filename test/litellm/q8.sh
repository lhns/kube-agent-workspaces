#!/usr/bin/env bash
# Q8: which hosts LiteLLM contacts by itself, how to switch that off, and whether it starts without a way out.
# Runs up.sh again afterwards.
. "$(dirname "$0")/lib.sh"
trap '"$HERE/up.sh"' EXIT
OFF=(-e LITELLM_LOCAL_MODEL_COST_MAP=True -e LITELLM_LOCAL_ANTHROPIC_BETA_HEADERS=True
  -e LITELLM_LOCAL_BLOG_POSTS=True -e LITELLM_LOCAL_POLICY_TEMPLATES=True -e LITELLM_LOCAL_AUTOROUTER_PRESETS=True)

capture() { # <label> [docker create options for the proxy]
  local label=$1; shift
  docker rm -f kaw-llm-proxy kaw-llm-sniff >/dev/null 2>&1
  # Holds the proxy's network namespace, so tcpdump runs before LiteLLM's first packet.
  docker run -d --name kaw-llm-sniff --network $NET --network-alias kaw-llm-proxy --cap-add NET_ADMIN --cap-add NET_RAW \
    $CAP $PYTHON_IMAGE sleep infinity >/dev/null
  docker exec kaw-llm-sniff apk add -q --no-cache tcpdump
  docker exec -d kaw-llm-sniff sh -c "tcpdump -i any -nn -l -T domain 'udp and host 127.0.0.11' >/tmp/dns 2>/dev/null"
  docker exec -d kaw-llm-sniff sh -c "tcpdump -i any -nn -l 'tcp[tcpflags] & (tcp-syn|tcp-ack) == tcp-syn' >/tmp/syn 2>/dev/null"
  sleep 3
  PROXY_NET=container:kaw-llm-sniff run_proxy "$HERE/config.yaml" "$@"
  wait_proxy
  probe q8-price.py
  sleep 120
  echo "-- $label: names looked up"
  docker exec kaw-llm-sniff sh -c "grep -oE ' (A|AAAA)\? [^ ]+' /tmp/dns | awk '{print \$2}' | sort | uniq -c"
  echo "-- $label: TCP connections opened (destination)"
  docker exec kaw-llm-sniff sh -c "grep -oE '> [0-9a-f.:]+:' /tmp/syn | grep -v '> 127\.' | sort | uniq -c"
}
# "./q8.sh internal" runs only the last part.
if [ "${1:-}" != internal ]; then
  capture "default"
  capture "with the LITELLM_LOCAL_* switches" "${OFF[@]}"
  docker rm -f kaw-llm-proxy kaw-llm-sniff >/dev/null
fi

echo; echo "== internal network: no way out"
export NET=kaw-llm-internal
"$HERE/up.sh"
docker exec kaw-llm-client python -c 'import socket
try: socket.create_connection(("1.1.1.1", 443), 3); print("internet reachable")
except OSError as e: print("no internet:", e)'
probe q8-price.py
run_proxy "$HERE/config.yaml" "${OFF[@]}"; wait_proxy
probe q8-price.py
unset NET
