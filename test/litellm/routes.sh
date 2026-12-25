#!/usr/bin/env bash
# The routes of Claude Code and Codex: what a key with them can send, and what is counted.
# Starts the stack with the chart's filter; ./down.sh removes it. Needs an image with bash and curl.
. "$(dirname "$0")/lib.sh"
CURL_IMAGE=${CURL_IMAGE:-node:24-bookworm}
CONFIG=routes.yaml "$HERE/up.sh" || exit 1
probe routes.py || failed=1
docker rm -f $PREFIX-harness >/dev/null 2>&1
docker run -d --name $PREFIX-harness --network $NET $CAP --entrypoint sleep $CURL_IMAGE infinity >/dev/null
# As a workspace's key: of a user, with the controller's routes.
key=$(docker exec $PREFIX-client python -c 'import sys; sys.path.insert(0, "/tmp"); from lib import *
api("POST", "/user/new", {"user_id": "q9", "user_role": "internal_user", "auto_create_key": False})
print(new_key(user_id="q9", models=["mock"], max_budget=5.0, allowed_routes=["/chat/completions",
    "/v1/chat/completions", "/models", "/v1/models", "/v1/messages", "/v1/messages/count_tokens", "/v1/responses"]))')
docker exec -i -e BASE=http://kaw-llm-proxy:4000/v1 -e KEY="$key" -e MODEL=mock -e OTHER=other $PREFIX-harness bash -s \
  <"$HERE/q9-workspace.sh" || failed=1
exit ${failed:-0}
