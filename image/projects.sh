#!/bin/sh
# Makes the projects that were asked for in this sandbox while it runs (ADR 0041). projects.js
# runs only while there are any on the list: most of the time none are, and it takes memory.
file=${KAW_PROJECTS_FILE:-/etc/kaw/projects/projects.json}
[ -e "$file" ] || exit 0
while :; do
  case $(cat "$file" 2>/dev/null) in
    '' | '[]') ;;
    *) KAW_PROJECTS_FILE=$file /usr/local/bin/node /etc/kaw/projects.js ;;
  esac
  sleep 2
done
