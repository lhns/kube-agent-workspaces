#!/usr/bin/env bash
# Starts Postgres, the mock provider, a canary provider, a client and LiteLLM.
. "$(dirname "$0")/lib.sh"
"$HERE/down.sh"
docker network create $([ $NET = kaw-llm-internal ] && echo --internal) $NET >/dev/null
docker run -d --name kaw-llm-db --network $NET $CAP \
  -e POSTGRES_USER=litellm -e POSTGRES_PASSWORD=throwaway -e POSTGRES_DB=litellm $POSTGRES_IMAGE >/dev/null
run_mock kaw-llm-mock
run_mock kaw-llm-canary
docker run -d --name kaw-llm-client --network $NET $CAP $PYTHON_IMAGE sleep infinity >/dev/null
until docker exec kaw-llm-db pg_isready -h 127.0.0.1 -U litellm >/dev/null 2>&1; do sleep 1; done
run_proxy "$HERE/config.yaml"
wait_proxy 600
