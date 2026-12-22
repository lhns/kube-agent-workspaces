#!/usr/bin/env bash
# Q9: with a model that relies on the provider's default address, where does custom_llm_provider send the
# configured key? Runs on a network without a way out; the canary stands in for api.openai.com.
# Needs up.sh, and restores the proxy afterwards.
. "$(dirname "$0")/lib.sh"
TMP=$(mktemp -d)
cleanup() {
  rm -rf "$TMP"
  run_proxy "$HERE/config.yaml"
  for c in db client mock canary; do docker network disconnect kaw-llm-internal "kaw-llm-$c" >/dev/null 2>&1; done
  docker network rm kaw-llm-internal >/dev/null 2>&1
  wait_proxy
}
trap cleanup EXIT
command -v cygpath >/dev/null && TMP=$(cygpath -m "$TMP")
docker network create --internal kaw-llm-internal >/dev/null
for c in db client mock canary; do docker network connect kaw-llm-internal "kaw-llm-$c"; done
grep -v 'api_base:' "$HERE/config.yaml" > "$TMP/noapibase.yaml"
PROXY_NET=kaw-llm-internal run_proxy "$TMP/noapibase.yaml" \
  -e DEEPSEEK_API_BASE=http://kaw-llm-mock:8000/v1 -e OPENAI_BASE_URL=http://kaw-llm-canary:8000/v1
wait_proxy
probe q9-vendor.py
