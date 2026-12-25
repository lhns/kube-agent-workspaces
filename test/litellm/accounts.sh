#!/usr/bin/env bash
# Accounts per user, what question 10 left open: two accounts of one vendor in one sandbox, a
# restart, an emptied database, and what the controller relies on. Starts its own stack of
# Postgres, LiteLLM and one Python container that is the fake provider and runs the probes;
# ./down.sh removes it.
. "$(dirname "$0")/lib.sh"
"$HERE/down.sh"
docker network create $NET >/dev/null
docker run -d --name $PREFIX-db --network $NET --network-alias kaw-llm-db $CAP \
  -e POSTGRES_USER=litellm -e POSTGRES_PASSWORD=throwaway -e POSTGRES_DB=litellm $POSTGRES_IMAGE >/dev/null
docker create --name $PREFIX-client --network $NET --network-alias kaw-llm-mock $CAP $PYTHON_IMAGE python -u /tmp/mock.py >/dev/null
docker cp "$HERE/mock.py" "$PREFIX-client:/tmp/mock.py"
docker start $PREFIX-client >/dev/null
until docker exec $PREFIX-db pg_isready -h 127.0.0.1 -U litellm >/dev/null 2>&1; do sleep 1; done
run_proxy "$HERE/accounts.yaml"
wait_proxy 600
probe accounts.py first
docker restart $PREFIX-proxy >/dev/null
wait_proxy
probe accounts.py restarted
docker stop $PREFIX-proxy >/dev/null
docker exec $PREFIX-db psql -q -U litellm -d litellm -c 'drop schema public cascade; create schema public;'
docker start $PREFIX-proxy >/dev/null
wait_proxy
probe accounts.py emptied
