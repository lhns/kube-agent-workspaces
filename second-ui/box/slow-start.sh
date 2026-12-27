#!/bin/sh
# For test.sh, as root and in place of the entrypoint: a machine so busy that omp and OpenCode's
# server take 90 s to start, during the first 100 s.
slow() { # NAME PROGRAM
  mv "$2" "$2.real"
  cat >"$2" <<END
#!/bin/sh
if [ ! -e /tmp/fast ] && { [ $1 = omp ] || [ "\$1" = serve ]; }; then sleep 90; fi
exec "$2.real" "\$@"
END
  chmod 755 "$2"
}
slow omp /opt/harness/bin/omp
slow opencode "$(readlink -f /opt/harness/bin/opencode)"
(sleep 100 && touch /tmp/fast) &
exec gosu paseo /usr/local/bin/kaw-entrypoint
