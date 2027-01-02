#!/bin/sh
# Makes the projects that were asked for in this sandbox while it runs (ADR 0041) and follows the
# owner's setup (ADR 0046). projects.js does both, and runs only while there is something of
# either: most of the time there is none, and it takes memory.
file=${KAW_PROJECTS_FILE:-/etc/kaw/projects/projects.json}
setup=${KAW_SETUP_FILE:-/etc/kaw/setup/setup.json}
# The folder of the setup is there before its file.
[ -e "$file" ] || [ -d "${setup%/*}" ] || exit 0
while :; do
  start=
  case $(cat "$file" 2>/dev/null) in '' | '[]') ;; *) start=1 ;; esac
  sh /etc/kaw/setup-wanted.sh "$setup" && start=1
  [ -z "$start" ] || KAW_PROJECTS_FILE=$file KAW_SETUP_FILE=$setup /usr/local/bin/node /etc/kaw/projects.js
  sleep 2
done
