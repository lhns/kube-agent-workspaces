#!/bin/sh
# Follows the list of the owner's accounts while the sandbox runs (ADR 0037). That it is there
# tells the controller that this image does so. The pod's file is read anew instead of watched:
# in gVisor no event tells of a change from outside.
# Usage: accounts-live.sh LIST, the list the start has set up already.
file=${KAW_ACCOUNTS_FILE:-/etc/kaw/accounts/accounts.json}
[ -e "$file" ] || exit 0
applied=$1 again='' wait=2
while :; do
  now=$(cat "$file" 2>/dev/null) || now=$applied
  if [ "$now" != "$applied" ] || [ -n "$again" ]; then
    if /usr/local/bin/node /etc/kaw/accounts-live.js $again; then
      applied=$now again='' wait=2
    else
      again=again
      [ "$wait" -ge 30 ] || wait=$((wait * 2))
    fi
  fi
  sleep "$wait"
done
