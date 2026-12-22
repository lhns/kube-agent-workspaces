#!/usr/bin/env bash
# Q7: size, start time, memory and CPU, and what happens while Postgres is down.
. "$(dirname "$0")/lib.sh"
stats() { docker stats --no-stream --format '{{.Name}} cpu={{.CPUPerc}} mem={{.MemUsage}}' kaw-llm-proxy kaw-llm-db; }
started() { # seconds from container start to the server listening
  local from to
  from=$(docker inspect -f '{{.State.StartedAt}}' kaw-llm-proxy)
  to=$(docker logs -t kaw-llm-proxy 2>&1 | grep 'Uvicorn running' | tail -1 | cut -d' ' -f1)
  echo "start to listening: $(($(date -d "$to" +%s) - $(date -d "$from" +%s))) s"
}
echo "== image sizes"; docker images --format '{{.Repository}}:{{.Tag}} {{.Size}}' | grep -E '^(ghcr.io/berriai/litellm|postgres):'
echo "== start, database already migrated"
docker restart kaw-llm-proxy >/dev/null; wait_proxy; started
echo "== idle, 60 s after start"; sleep 60; stats
echo "== 20 parallel streams"
probe q7-load.py & sleep 15
for i in 1 2 3 4; do stats; sleep 5; done
wait
echo "== idle again after 60 s"; sleep 60; stats

TMP=$(mktemp -d); trap 'rm -rf "$TMP"; docker start kaw-llm-db >/dev/null; run_proxy "$HERE/config.yaml"; wait_proxy' EXIT
command -v cygpath >/dev/null && TMP=$(cygpath -m "$TMP")
{ cat "$HERE/config.yaml"; printf 'general_settings:\n  allow_requests_on_db_unavailable: true\n'; } > "$TMP/allow.yaml"
for case in default allow_requests_on_db_unavailable; do
  [ $case = default ] || { run_proxy "$TMP/allow.yaml"; wait_proxy; }
  echo; echo "== Postgres down, $case"
  KEYS=$(probe q7-db.py prepare)
  docker stop kaw-llm-db >/dev/null
  probe q7-db.py down "$KEYS"
  docker start kaw-llm-db >/dev/null
  echo "-- Postgres back; spend 30 s later (warm: 1 call before the outage, plus those that passed)"
  probe q7-db.py after "$KEYS"
done

echo; echo "== is the outage call counted later? default config, no proxy restart"
run_proxy "$HERE/config.yaml"; wait_proxy
KEY=$(probe q7-flush.py prepare)
docker stop kaw-llm-db >/dev/null
probe q7-flush.py down "$KEY"
docker start kaw-llm-db >/dev/null
probe q7-flush.py after "$KEY"
