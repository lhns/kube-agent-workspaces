#!/bin/sh
# The home volume starts empty, and Paseo's provider switches live only there.
# Seed them once; later starts only add settings an existing file doesn't have (paseo-setup.js).
set -eu

# Started as root, Paseo drops to its user later: create the file as that user. A new
# volume belongs to root; hand it over as the base entrypoint would, only later.
as=
if [ "$(id -u)" = 0 ]; then
  [ "$(stat -c %u "$HOME")" != 0 ] || chown paseo:paseo "$HOME"
  as="gosu paseo"
fi
$as sh -c '
  umask 077
  dir=${PASEO_HOME:-/home/paseo/.paseo}
  mkdir -p "$dir"
  [ -e "$dir/config.json" ] || cp /etc/kaw/paseo-config.json "$dir/config.json"
  node /etc/kaw/paseo-setup.js || echo "kaw: config.json was not updated" >&2
  # The provider files must not keep a workspace from starting.
  node /etc/kaw/litellm-setup.js || echo "kaw: the LiteLLM provider was not set up" >&2
'

exec /usr/local/bin/paseo-docker-entrypoint "$@"
