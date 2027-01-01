# every case of the table; then each crash point of each change; then a full disk
J() { printf '%s' "$1" > /tmp/s.json; }; export SETUP_FILE=/tmp/s.json; go() { J "$1"; node /tmp/helper.js once | sed 's/ [0-9]*ms$//'; }
new() { export HOME=/tmp/hh; chmod -R u+w $HOME 2>/dev/null; rm -rf $HOME; mkdir -p $HOME; cd $HOME; }; ls_() { find . -path ./.kaw -prune -o \( -type f -o -type l \) -print | sort | while read f; do [ -L $f ] && echo "$f -> $(readlink $f)" || echo "$f=$(head -c 30 $f | tr '\n' ' ')"; done | tr '\n' ';'; echo; }
V1='{"files":{".claude/CLAUDE.md":{"content":"one\n"},".codex/AGENTS.md":{"link":".claude/CLAUDE.md"},".local/bin/hi":{"content":"#!/bin/sh\necho hi\n","executable":true}}}'
V2=$(echo "$V1" | sed 's/one/two/'); OFF='{"files":{}}'
echo "-- in, changed, off"; new; go "$V1"; ls_; .local/bin/hi; go "$V2"; ls_; go $OFF; ls_
echo "-- own file there; deleted; changed; off; on"; new; mkdir .claude; echo own > .claude/CLAUDE.md; go "$V1"; rm .local/bin/hi; go "$V1"; go "$(echo "$V2" | sed 's/echo hi/echo ho/')"; ls_; go $OFF; ls_; go "$V1"; ls_
echo "-- use mine"; h=$(node /tmp/helper.js once | sed 's/.*seen":"\([0-9a-z]*\)".*/\1/'); node /tmp/helper.js replace .claude/CLAUDE.md wrong; node /tmp/helper.js replace .claude/CLAUDE.md $h; ls_; cat .kaw/setup/replaced/.claude/CLAUDE.md; rm .claude/CLAUDE.md; echo "deleted again on purpose:"; go "$V2"; ls_
echo "-- link, folder of files, and back"; new; L='{"files":{".claude/skills/a/S.md":{"content":"a"},".agents/skills":{"link":".claude/skills"}}}'; F='{"files":{".claude/skills/a/S.md":{"content":"a"},".agents/skills/a/S.md":{"content":"b"}}}'; go "$L"; ls_; go "$F"; ls_; go "$L"; ls_; go "$F"; echo x > .agents/skills/own; go "$L"; ls_
echo "-- a file where a folder is needed, a folder where a file is wanted"; new; echo f > .foo; mkdir -p .bar/x; go '{"files":{".foo/a":{"content":"1"},".bar":{"content":"1"},".ok":{"content":"1"}}}'; ls_
echo "-- crashes"; bad=0; total=0
try() { # BEFORE AFTER EXPECTED: crash at step n, then again; the end must be as without a crash
 for n in $(seq 40); do new; go "$1" >/dev/null; J "$2"; CRASH=$n node /tmp/helper.js once >/dev/null 2>&1 && break; total=$((total+1)); a=$(go "$2"); b=$(ls_); go $OFF >/dev/null; c=$(ls_)
  [ "$a|$b|$c" = "{\"kept\":[],\"full\":false}|$3|" ] || { bad=$((bad+1)); echo "  step $n: $a | $b | $c"; }; done; }
E1=$(new; go "$V1" >/dev/null; ls_); E2=$(new; go "$V2" >/dev/null; ls_); EL=$(new; go "$L" >/dev/null; ls_); EF=$(new; go "$F" >/dev/null; ls_)
try $OFF "$V1" "$E1"; try "$V1" "$V2" "$E2"; try "$V1" $OFF ""; try "$L" "$F" "$EF"; try "$F" "$L" "$EL"; echo "crashed $total times, wrong $bad"
if [ -d /small ]; then echo "-- full disk"; export HOME=/small; cd /small; rm -rf /small/* /small/.[a-z]*; go "$V1"; BIG=$(head -c 300000 /dev/zero | tr '\0' x); W="{\"files\":{\".claude/CLAUDE.md\":{\"content\":\"$BIG\"},\".local/bin/hi\":{\"content\":\"new\"}}}"; dd if=/dev/zero of=/small/fill bs=1k 2>/dev/null; df -k /small | tail -1; go "$W"; find . -name 'new' -o -name hi; echo "still full, off:"; go $OFF; ls_; echo "full at the first arrival:"; dd if=/dev/zero of=/small/fill2 bs=1k 2>/dev/null; go "$V1"; rm -f fill fill2; echo "room again:"; go "$V1"; ls_; fi
