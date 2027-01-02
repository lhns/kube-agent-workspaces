#!/bin/sh
# The home volume starts empty, and Paseo's provider switches live only there.
# Seed them once; later starts only add settings an existing file doesn't have (paseo-setup.js).
# Also makes package managers that ignore the usual variables work behind the sandbox's proxy.
set -eu

# PATH has folders of the home volume before the system's (Dockerfile). Nothing that starts
# the sandbox may be taken from there, least of all as root: only the last process gets them.
export KAW_PATH="$PATH"
PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin

# Started as root, Paseo drops to its user later: create the file as that user. A new
# volume belongs to root; hand it over as the base entrypoint would, only later.
as=
if [ "$(id -u)" = 0 ]; then
  [ "$(stat -c %u "$HOME")" != 0 ] || chown paseo:paseo "$HOME"
  as="gosu paseo"
fi
accounts=$(cat "${KAW_ACCOUNTS_FILE:-/etc/kaw/accounts/accounts.json}" 2>/dev/null) || accounts=
$as sh -c '
  umask 077
  dir=${PASEO_HOME:-/home/paseo/.paseo}
  mkdir -p "$dir"
  # Renamed into place: a full disk must not leave half a file.
  [ -e "$dir/config.json" ] ||
    { cp /etc/kaw/paseo-config.json "$dir/config.json.tmp" && mv "$dir/config.json.tmp" "$dir/config.json"; }
  /usr/local/bin/node /etc/kaw/paseo-setup.js || echo "kaw: config.json was not updated" >&2
  # The provider files must not keep a workspace from starting.
  /usr/local/bin/node /etc/kaw/litellm-setup.js || echo "kaw: the LiteLLM provider was not set up" >&2
'

# The files of the owner's setup (ADR 0046), after the platform's own and before the servers.
# What isn't done within 10 seconds the helper does later; nothing there may stop the start.
setup=${KAW_SETUP_FILE:-/etc/kaw/setup/setup.json}
if [ -e "$setup" ] && $as sh /etc/kaw/setup-wanted.sh "$setup"; then
  $as timeout -s KILL 10 /usr/local/bin/node /etc/kaw/setup.js once || echo "kaw: the setup's files were not all laid out" >&2
fi

$as sh /etc/kaw/accounts-live.sh "$accounts" &

# A login from before Git accounts is removed; it must not hold the start up (github-logout.sh).
if [ "${GH_TOKEN:-}" = placeholder_git ]; then
  $as sh /etc/kaw/github-logout.sh >/dev/null 2>&1 &
fi

# The sandbox reaches the internet through a proxy that opens TLS with its own CA, which the
# controller names in HTTPS_PROXY and SSL_CERT_FILE. git, curl, npm, Go, Ruby and uv follow
# those; these do not.
if [ -n "${HTTPS_PROXY:-}" ] && [ -n "${SSL_CERT_FILE:-}" ]; then
  export PIP_CERT="$SSL_CERT_FILE" REQUESTS_CA_BUNDLE="$SSL_CERT_FILE" CARGO_HTTP_CAINFO="$SSL_CERT_FILE"
  export YARN_HTTPS_PROXY="$HTTPS_PROXY" YARN_HTTPS_CA_FILE_PATH="$SSL_CERT_FILE"
  # Node's own fetch, with which corepack gets yarn and pnpm.
  export NODE_USE_ENV_PROXY=1
  # Java reads none of them: give it the proxy and a truststore of the same CAs.
  truststore=/tmp/kaw-truststore.jks
  if java=$($as /usr/local/bin/node /etc/kaw/java-proxy.js "$truststore"); then
    export JAVA_TOOL_OPTIONS="$java${JAVA_TOOL_OPTIONS:+ $JAVA_TOOL_OPTIONS}"
  else
    echo "kaw: Java was not set up for the proxy" >&2
  fi
fi

# Here, so that the setup's script gets the proxy's variables.
$as sh /etc/kaw/projects.sh &

# The second interface's server, only in the image that has it (second-ui/box, ADR 0040). Here,
# so that it gets the proxy's variables, and beside Paseo, which stays the container's process.
[ ! -x /opt/second-ui/run ] || $as /opt/second-ui/run &

# It runs on this PATH too, and hands KAW_PATH to what it starts (Dockerfile).
exec /usr/local/bin/paseo-docker-entrypoint "$@"
