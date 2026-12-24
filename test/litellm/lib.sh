# Shared names and helpers. All secrets here are throwaway values for a fake provider.
export MSYS_NO_PATHCONV=1
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
# docker is a Windows program under Git Bash and needs a Windows path.
command -v cygpath >/dev/null && HERE=$(cygpath -m "$HERE")

LITELLM_IMAGE=${LITELLM_IMAGE:-ghcr.io/berriai/litellm:v1.114.2@sha256:bbd6a42197374609fba9da8ca2e4a48d96cae2c60662d94ecd4627fe3481bec3}
POSTGRES_IMAGE=${POSTGRES_IMAGE:-postgres:17-alpine@sha256:84962f84a57fd2e6333de040999ad81cb6497e10bbf428579955fec06c5db325}
PYTHON_IMAGE=python:3.13-alpine@sha256:2dafa4c95926379dcc636436837cce19e084c7c42cf65f141e011529febca06e
# Containers and networks start with this, for hosts that others use too. Inside the network
# the names stay kaw-llm-*.
PREFIX=${PREFIX:-kaw-llm}
NET=${NET:-$PREFIX-net}
MASTER=sk-throwaway-master
# No inherited search domains: on a network without a way out they make every name lookup fail.
CAP=${CAP:-"--memory 3g --cpus 2 --dns-search ."}

# run_mock <name>: a fake provider on port 8000.
run_mock() {
  local name=$PREFIX-${1#kaw-llm-}
  docker create --name "$name" --network $NET --network-alias "$1" $CAP $PYTHON_IMAGE python -u /tmp/mock.py >/dev/null
  docker cp "$HERE/mock.py" "$name:/tmp/mock.py"
  docker start "$name" >/dev/null
}

# run_proxy <config file> [docker create options...]
run_proxy() {
  local config=$1; shift
  docker rm -f $PREFIX-proxy >/dev/null 2>&1
  docker create --name $PREFIX-proxy --network ${PROXY_NET:-$NET} --network-alias kaw-llm-proxy $CAP \
    -e DATABASE_URL=postgresql://litellm:throwaway@kaw-llm-db:5432/litellm \
    -e LITELLM_MASTER_KEY=$MASTER -e LITELLM_SALT_KEY=sk-throwaway-salt \
    "$@" $LITELLM_IMAGE --config /tmp/config.yaml --port 4000 >/dev/null
  docker cp "$config" $PREFIX-proxy:/tmp/config.yaml
  docker cp "$HERE/hook.py" $PREFIX-proxy:/tmp/hook.py
  # The chart's filter, for the configurations that name it.
  docker cp "$HERE/../../charts/kube-agent-workspaces/files/kaw_filter.py" $PREFIX-proxy:/tmp/kaw_filter.py
  docker start $PREFIX-proxy >/dev/null
}

wait_proxy() {
  local start=$SECONDS
  until docker exec $PREFIX-client python -c \
    'import urllib.request;urllib.request.urlopen("http://kaw-llm-proxy:4000/health/readiness",timeout=2)' 2>/dev/null; do
    if [ $((SECONDS - start)) -gt ${1:-600} ]; then echo "proxy not ready" >&2; docker logs --tail 30 $PREFIX-proxy >&2; return 1; fi
    sleep 1
  done
  echo "proxy ready after $((SECONDS - start)) s"
}

# probe <script> [args]: runs a Python file in the client container, next to lib.py.
probe() {
  docker cp "$HERE/lib.py" $PREFIX-client:/tmp/lib.py
  docker cp "$HERE/$1" "$PREFIX-client:/tmp/$1"
  docker exec $PREFIX-client python -u "/tmp/$1" "${@:2}"
}

psql_db() { docker exec $PREFIX-db psql -U litellm -d litellm -At -F ' | ' -c "$1"; }
