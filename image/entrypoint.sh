#!/bin/sh
# The home volume starts empty, and Paseo's provider switches live only there.
# Seed them once; an existing file is never touched.
set -eu

# Started as root, Paseo drops to its user later: create the file as that user.
as=
if [ "$(id -u)" = 0 ]; then as="gosu paseo"; fi
$as sh -c '
  umask 077
  dir=${PASEO_HOME:-/home/paseo/.paseo}
  mkdir -p "$dir"
  [ -e "$dir/config.json" ] || cp /etc/kaw/paseo-config.json "$dir/config.json"
'

exec /usr/local/bin/paseo-docker-entrypoint "$@"
