#!/usr/bin/env bash
# What of the harnesses' requests reaches the vendor, and of its answers the harness: the requests
# are those the image's harnesses send, recorded now. Starts its own stack; ./down.sh removes it.
# Usage: test/litellm/unchanged.sh <workspace image>
. "$(dirname "$0")/lib.sh"
recorded=$(mktemp)
command -v cygpath >/dev/null && recorded=$(cygpath -m "$recorded")
KAW_TEST_NAME=$PREFIX-harness "$HERE/../harness-requests/check.sh" "$1" "$recorded" || exit 1
"$HERE/down.sh"
docker network create $NET >/dev/null
docker run -d --name $PREFIX-db --network $NET --network-alias kaw-llm-db $CAP \
  -e POSTGRES_USER=litellm -e POSTGRES_PASSWORD=throwaway -e POSTGRES_DB=litellm $POSTGRES_IMAGE >/dev/null
docker run -d --name $PREFIX-client --network $NET --network-alias kaw-llm-mock $CAP $PYTHON_IMAGE sleep infinity >/dev/null
until docker exec $PREFIX-db pg_isready -h 127.0.0.1 -U litellm >/dev/null 2>&1; do sleep 1; done
# As the chart: nothing from the internet.
run_proxy "$HERE/accounts.yaml" -e LITELLM_LOCAL_MODEL_COST_MAP=True -e LITELLM_LOCAL_ANTHROPIC_BETA_HEADERS=True
wait_proxy 600
docker cp "$recorded" $PREFIX-client:/tmp/requests.jsonl
rm "$recorded"
probe unchanged.py
