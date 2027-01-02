#!/bin/sh
# Is there anything to do for the owner's setup? Without starting Node, which most sandboxes
# never need for it. Usage: setup-wanted.sh SETUP.JSON
# A note of what was put into the home.
[ ! -e "$HOME/.kaw/setup/record.json" ] || exit 0
[ -e "$1" ] || exit 1
# Neither files nor a script. In a text of the setup these quotes would have a backslash.
! grep -qF '"files":{}}' "$1"
