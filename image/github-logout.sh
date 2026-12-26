#!/bin/sh
# Removes a login to github.com that a user made inside the sandbox, before Git accounts took its
# place (ADR 0035): its token is where agents can read it. The entrypoint runs this in the
# background, only where the platform's stand-in is in GH_TOKEN.
set -u
unset GH_TOKEN
gh=/usr/local/bin/gh
# Each login in turn: after one, gh makes the next the active one.
for _ in 1 2 3 4 5 6 7 8 9 10; do
  user=$($gh config get -h github.com user 2>/dev/null) && [ -n "$user" ] || break
  # The name and address that kaw-github-login wrote for this login would win over every chosen
  # account. Others are the user's own.
  case $(git config --global user.email 2>/dev/null) in
    *[0-9]+"$user"@users.noreply.github.com)
      git config --global --unset user.name
      git config --global --unset user.email
      ;;
  esac
  # The first also ends the token at GitHub; where that can't be reached, it leaves the disk.
  timeout 30 $gh auth logout --hostname github.com --user "$user" </dev/null ||
    timeout 30 $gh auth logout --hostname github.com --user "$user" --no-revoke </dev/null || break
done
