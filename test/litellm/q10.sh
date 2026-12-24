#!/usr/bin/env bash
# Question 10, what accounts per user would rest on. Starts the stack; ./down.sh removes it.
. "$(dirname "$0")/lib.sh"
CONFIG=q10.yaml "$HERE/up.sh" || exit 1
# A secret of LiteLLM's environment, to see whether a stored model can name it.
run_proxy "$HERE/q10.yaml" -e KAW_SECRET=sk-proxy-own-secret -e KAW_BASE=http://kaw-llm-canary:8000/v1
wait_proxy
docker rm -f $PREFIX-anthropic >/dev/null 2>&1
docker create --name $PREFIX-anthropic --network $NET --network-alias kaw-llm-anthropic $CAP $PYTHON_IMAGE \
  python -u /tmp/q10-anthropic.py >/dev/null
docker cp "$HERE/q10-anthropic.py" $PREFIX-anthropic:/tmp/q10-anthropic.py
docker start $PREFIX-anthropic >/dev/null
probe q10.py
probe q10-prefix.py
probe q10-oauth.py
probe q10-deploy.py add
docker restart $PREFIX-proxy >/dev/null
wait_proxy
probe q10-deploy.py after
probe q10-marker.py
sleep 90 # the batch writers
echo "rows with the word in the database:"
docker exec $PREFIX-db sh -c 'pg_dump -U litellm --data-only --inserts litellm' | grep -c quetzalcoatl7731
docker exec $PREFIX-db sh -c 'pg_dump -U litellm --data-only --inserts litellm' | grep quetzalcoatl7731 | grep -o 'INSERT INTO public\."[A-Za-z_]*"' | sort | uniq -c
echo "log lines with the word:"
docker logs $PREFIX-proxy 2>&1 | grep -c quetzalcoatl7731
