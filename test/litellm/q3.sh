#!/usr/bin/env bash
# Q3: what OpenCode and omp do with a virtual key, with budget left and with the budget used up.
# Needs up.sh. Builds the harness image once (about 2.6 GB).
. "$(dirname "$0")/lib.sh"
LIMIT=${LIMIT:-600}
docker image inspect kaw-llm-harness:test >/dev/null 2>&1 || docker build -t kaw-llm-harness:test - < "$HERE/Dockerfile.harness"
docker rm -f kaw-llm-harness >/dev/null 2>&1
docker run -d --name kaw-llm-harness --network $NET $CAP kaw-llm-harness:test sleep infinity >/dev/null
docker exec kaw-llm-harness mkdir -p /home/node/.config/opencode /home/node/.omp/agent /home/node/work
docker cp "$HERE/opencode.json" kaw-llm-harness:/home/node/.config/opencode/opencode.json
docker cp "$HERE/omp-models.yml" kaw-llm-harness:/home/node/.omp/agent/models.yml
docker exec -u 0 kaw-llm-harness chown -R node:node /home/node

run_one() { # <name> <budget case> <command...>
  local name=$1 case=$2; shift 2
  local key; key=$(probe q3_key.py "$case")
  docker restart -t 1 kaw-llm-harness >/dev/null # no background server of the last run
  local since; since=$(docker exec kaw-llm-client python -c 'import datetime as d;print(d.datetime.now(d.timezone.utc).isoformat())')
  probe q3_mock.py reset
  local start=$SECONDS
  echo; echo "== $name, budget $case"
  docker exec -e LITELLM_API_KEY="$key" -w /home/node/work kaw-llm-harness timeout $LIMIT "$@" </dev/null 2>&1 | tail -c 1500
  echo "-- exit ${PIPESTATUS[0]} after $((SECONDS - start)) s (124 = killed after $LIMIT s)"
  echo "-- requests at LiteLLM:"
  docker logs --since "$since" kaw-llm-proxy 2>&1 | grep -o '"POST [^"]*" [0-9]*' | sort | uniq -c
  echo "-- requests at the provider:"
  probe q3_mock.py show
  sleep 20
  probe q3_spend.py "$key"
}

for case in left used-up; do
  run_one opencode $case opencode run "Say hello in one word."
  run_one omp $case omp -p "Say hello in one word." --model litellm/deepseek/deepseek-v4-pro
done
