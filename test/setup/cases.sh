#!/bin/bash
# The tables of docs/research/my-files.md section 4 against setup.js: every case, then a kill at
# every step of each change, then a full disk (needs a small file system at /small).
# Run in the image, from this folder: bash cases.sh [table|killed|full] (without: all)
set -u
part=${1:-all}
is() { [ "$part" = all ] || [ "$part" = "$1" ]; }
cd "$(dirname "$0")" || exit 1
here=$PWD
export KAW_SETUP_FILE=/tmp/cases-setup.json
failed=0 checks=0
expect() { # WHAT GOT WANT
  checks=$((checks + 1))
  [ "$2" = "$3" ] || { failed=1; printf 'FAIL: %s\n  got:  %s\n  want: %s\n' "$1" "$2" "$3"; }
}
# The setup as the platform writes it, from {"files":…,"script":…}.
J() { local v; v=$(printf %s "$1" | md5sum | cut -c1-32); printf '{"version":"%s",%s\n' "$v" "${1#\{}" >"$KAW_SETUP_FILE"; }
drive() { timeout 20 node "$here/drive.js" "$@"; }
go() { J "$1"; drive; }
seen() { SEEN="$1" drive 2>&1 >/dev/null; }
new() {
  export HOME=/tmp/cases-home
  chmod -R u+rwx "$HOME" 2>/dev/null
  rm -rf "$HOME" /tmp/outside "$KAW_SETUP_FILE"
  mkdir -p "$HOME" /tmp/outside
  cd "$HOME" || exit 1
}
tree() { # the home without the record
  find . -path ./.kaw -prune -o \( -type f -o -type l \) ! -name 'fill*' -print | sort | while read -r f; do
    if [ -L "$f" ]; then printf '%s -> %s;' "$f" "$(readlink "$f")"; else printf '%s=%s;' "$f" "$(head -c 30 "$f" | tr '\n' ' ')"; fi
  done
}
record() { [ -e "$HOME/.kaw/setup/record.json" ] && echo yes || echo no; }

V1='{"files":{".claude/CLAUDE.md":{"content":"one\n"},".codex/AGENTS.md":{"link":".claude/CLAUDE.md"},".local/bin/hi":{"content":"#!/bin/sh\necho hi\n","executable":true}}}'
V2=${V1/one/two}
V3=${V2/echo hi/echo ho}
OFF='{"files":{}}'
IN1='./.claude/CLAUDE.md=one ;./.codex/AGENTS.md -> ../.claude/CLAUDE.md;./.local/bin/hi=#!/bin/sh echo hi ;'
IN2=${IN1/one/two}
L='{"files":{".claude/skills/a/S.md":{"content":"a"},".agents/skills":{"link":".claude/skills"}}}'
F='{"files":{".claude/skills/a/S.md":{"content":"a"},".agents/skills/a/S.md":{"content":"b"}}}'

if is table; then
new
expect "in" "$(go "$V1")" "kept=[]"
expect "in, files" "$(tree)" "$IN1"
expect "a program runs" "$(.local/bin/hi)" hi
expect "changed" "$(go "$V2")" "kept=[]"
expect "changed, files" "$(tree)" "$IN2"
expect "off" "$(go "$OFF")" "kept=[]"
expect "off, files" "$(tree)$(ls -A)" ".kaw"
expect "off leaves no note" "$(record)" no

new
mkdir .claude && echo own >.claude/CLAUDE.md
expect "a file there" "$(go "$V1")" "kept=[.claude/CLAUDE.md:there]"
rm .local/bin/hi
expect "deleted" "$(go "$V1")" "kept=[.claude/CLAUDE.md:there .local/bin/hi:deleted]"
expect "deleted, changed in the setup" "$(go "$V3")" "kept=[.claude/CLAUDE.md:there .local/bin/hi:deleted]"
expect "stays away" "$(tree)" "./.claude/CLAUDE.md=own ;./.codex/AGENTS.md -> ../.claude/CLAUDE.md;"
expect "off" "$(go "$OFF")" "kept=[]"
expect "off, own stays" "$(tree)" "./.claude/CLAUDE.md=own ;"
expect "on again" "$(go "$V1")" "kept=[.claude/CLAUDE.md:there]"
expect "on again, files" "$(tree)" "./.claude/CLAUDE.md=own ;./.codex/AGENTS.md -> ../.claude/CLAUDE.md;./.local/bin/hi=#!/bin/sh echo hi ;"

# What the sandbox changed is named, also while the setup says nothing new, and stays.
new
go "$V1" >/dev/null
echo mine >.claude/CLAUDE.md
chmod -x .local/bin/hi
expect "changed here" "$(go "$V1")" "kept=[.claude/CLAUDE.md:changed .local/bin/hi:changed]"
expect "changed on both sides" "$(go "$V2")" "kept=[.claude/CLAUDE.md:changed .local/bin/hi:changed]"
expect "off keeps them" "$(go "$OFF")" "kept=[.claude/CLAUDE.md:changed .local/bin/hi:changed]"
expect "off keeps them, files" "$(tree)" "./.claude/CLAUDE.md=mine ;./.local/bin/hi=#!/bin/sh echo hi ;"
expect "with a note" "$(record)" yes
h=$(seen .claude/CLAUDE.md)
expect "use mine, not what was seen" "$(drive replace .claude/CLAUDE.md 00)" 409
expect "use mine, no such path" "$(drive replace .bashrc "")" 409
expect "use mine, switched off, removes" "$(drive replace .claude/CLAUDE.md "$h")" "kept=[.local/bin/hi:changed]"
expect "removed" "$(tree)" "./.local/bin/hi=#!/bin/sh echo hi ;"
expect "old one kept" "$(cat .kaw/setup/replaced/.claude/CLAUDE.md)" mine
drive replace .local/bin/hi "$(seen .local/bin/hi)" >/dev/null
expect "nothing left, no note" "$(tree)$(record)" no

new
mkdir .claude && echo own >.claude/CLAUDE.md
go "$V1" >/dev/null
h=$(seen .claude/CLAUDE.md)
echo later >.claude/CLAUDE.md
expect "changed since it was seen" "$(drive replace .claude/CLAUDE.md "$h")" 409
expect "nothing done" "$(cat .claude/CLAUDE.md)" later
expect "use mine" "$(drive replace .claude/CLAUDE.md "$(seen .claude/CLAUDE.md)")" "kept=[]"
expect "mine is there" "$(cat .claude/CLAUDE.md)" one
expect "old one kept" "$(cat .kaw/setup/replaced/.claude/CLAUDE.md)" later
echo again >.claude/CLAUDE.md
drive replace .claude/CLAUDE.md "$(seen .claude/CLAUDE.md)" >/dev/null
expect "no earlier one written over" "$(cat .kaw/setup/replaced/.claude/CLAUDE.md*)" "$(printf 'later\nagain')"
rm .claude/CLAUDE.md
expect "deleted again on purpose" "$(go "$V2")" "kept=[.claude/CLAUDE.md:deleted]"
expect "use mine for a deleted one" "$(drive replace .claude/CLAUDE.md "")" "kept=[]"
expect "there again" "$(cat .claude/CLAUDE.md)" two

# Also the place for the old ones doesn't lead into the platform's folders.
new
mkdir .paseo
go '{"files":{"d":{"link":"x"}}}' >/dev/null
rm d && ln -s "$PWD/.paseo" d
drive replace d "$(seen d)" >/dev/null
go '{"files":{"d/f":{"content":"1"}}}' >/dev/null
echo mine >d/f
expect "use mine below a replaced link" "$(drive replace d/f "$(seen d/f)")" "kept=[]"
expect "not through the old link" "$(ls -A .paseo)$(cat .kaw/setup/replaced/*-f)" mine

# The same as the setup's isn't taken over: switching off leaves it.
new
mkdir .claude && echo one >.claude/CLAUDE.md
expect "an equal file there" "$(go "$V1")" "kept=[]"
go "$OFF" >/dev/null
expect "an equal file stays" "$(tree)" "./.claude/CLAUDE.md=one ;"

new
TL='./.agents/skills -> ../.claude/skills;./.claude/skills/a/S.md=a;'
TF='./.agents/skills/a/S.md=b;./.claude/skills/a/S.md=a;'
expect "link" "$(go "$L") $(tree)" "kept=[] $TL"
expect "link to files" "$(go "$F") $(tree)" "kept=[] $TF"
expect "files to link" "$(go "$L") $(tree)" "kept=[] $TL"
go "$F" >/dev/null
echo x >.agents/skills/own
expect "a folder where a link is wanted" "$(go "$L")" "kept=[.agents/skills:blocked]"
expect "its file stays" "$(tree)" "./.agents/skills/own=x ;./.claude/skills/a/S.md=a;"
new
go '{"files":{"a/b":{"link":"a"}}}' >/dev/null
expect "a link to its own folder" "$(readlink a/b)" .

new
echo f >.foo
mkdir -p .bar/x .empty/y
echo o >.bar/x/own
expect "blocked" "$(go '{"files":{".foo/a":{"content":"1"},".bar":{"content":"1"},".empty":{"content":"1"},".ok":{"content":"1"}}}')" "kept=[.bar:blocked .foo/a:blocked]"
expect "blocked, files" "$(tree)" "./.bar/x/own=o ;./.empty=1;./.foo=f ;./.ok=1;"
go "$OFF" >/dev/null
expect "blocked, off" "$(tree)" "./.bar/x/own=o ;./.foo=f ;"

new
mkdir -m 000 closed
expect "a folder that can't be entered holds up nothing else" "$(go '{"files":{"closed/f":{"content":"1"},"open":{"content":"1"}}}' 2>/dev/null) $(cat open)" "kept=[closed/f:blocked] 1"
chmod 700 closed

# Not known is not off.
new
go "$V1" >/dev/null
rm "$KAW_SETUP_FILE"
expect "no setup.json" "$(drive) $(tree)" "kept=[] $IN1"
for bad in '{"files":{' '{"files":{".paseo/x":{"content":""}}}' '{"files":{"../x":{"content":""}}}' '{"files":{"/x":{"content":""}}}' \
  '{"files":{"a//b":{"content":""}}}' '{"files":{"a/./b":{"content":""}}}' '{"files":{".KAW/x":{"content":""}}}' '{"files":{".ｔ3":{"content":""}}}' \
  '{"files":{"a\u0001":{"content":""}}}' '{"files":{"a\u200bb":{"content":""}}}' '{"files":{"a":{"content":""},"a/b":{"content":""}}}' \
  '{"files":{"a":{"link":".paseo/config.json"}}}' '{"files":{"a":{"link":"../.."}}}' '{"files":{"a":{"content":"\u0000"}}}' \
  '{"files":{"~/a":{"content":""}}}' '{"files":[]}' '{"script":"x"}'; do
  J "$bad"
  expect "unusable setup $bad" "$(drive 2>/dev/null) $(tree)" "kept=[] $IN1"
done
printf 'not json' >"$KAW_SETUP_FILE"
expect "half a setup.json" "$(drive 2>/dev/null) $(tree)" "kept=[] $IN1"

# Never through a link out of the home or into the platform's folders, links made here too.
new
mkdir -p .paseo .t3 .kaw x y
ln -s .paseo p
ln -s .t3 t
ln -s .kaw k
ln -s /tmp/outside o
ln -s "$PWD/.paseo" abs
ln -s nowhere dead
ln -s x .claude
ln -s y .codex
inside='{"files":{"p/f":{"content":"1"},"t/f":{"content":"1"},"k/f":{"content":"1"},"o/f":{"content":"1"},"abs/f":{"content":"1"},"dead/f":{"content":"1"},".claude/ok":{"content":"1"},".codex/l":{"link":".claude/ok"}}}'
expect "links that lead away" "$(go "$inside")" "kept=[abs/f:blocked dead/f:blocked k/f:blocked o/f:blocked p/f:blocked t/f:blocked]"
expect "nothing written there" "$(ls -A .paseo .t3 /tmp/outside | grep -vc ':$\|^$')$(ls .kaw)" "0setup"
expect "a link within the home is followed, and a link set from where it is" "$(cat x/ok)$(cat y/l)$(readlink y/l)" "11../.claude/ok"
# A folder of the platform's that is itself a link.
rm -rf .t3 && mkdir z && ln -s z .t3
expect "where a link of the platform's leads" "$(go '{"files":{"z/f":{"content":"1"}}}')" "kept=[z/f:blocked]"
new
go '{"files":{"d/f":{"content":"1"}}}' >/dev/null
mkdir -p .paseo && printf 1 >.paseo/f && rm -r d && ln -s .paseo d
expect "removing doesn't go through either" "$(go "$OFF") $(cat .paseo/f)" "kept=[] 1"

new
go "$V1" >/dev/null
rm .claude/CLAUDE.md && mkfifo .claude/CLAUDE.md
expect "a pipe where a file was" "$(go "$V2")" "kept=[.claude/CLAUDE.md:blocked]"
rm .claude/CLAUDE.md && head -c 3000000 /dev/zero >.claude/CLAUDE.md
expect "a huge file" "$(go "$V2")" "kept=[.claude/CLAUDE.md:changed]"
expect "a huge file is replaced" "$(drive replace .claude/CLAUDE.md "$(seen .claude/CLAUDE.md)") $(cat .claude/CLAUDE.md) $(stat -c %s .kaw/setup/replaced/.claude/CLAUDE.md)" "kept=[] two 3000000"
rm .kaw/setup/record.json && mkfifo .kaw/setup/record.json
expect "a pipe where the record was" "$(go "$V2" 2>/dev/null)" "kept=[]"
rm -f .kaw/setup/record.json && echo broken >.kaw/setup/record.json
expect "a broken record makes nothing ours" "$(go "$V3" 2>/dev/null) $(tree)" "kept=[.local/bin/hi:there] $IN2"

new
expect "odd names" "$(go '{"files":{"__proto__":{"content":"p"},"constructor":{"content":"c"},"a b/'"'"'$x":{"content":"q"},"empty":{"content":""}}}')" "kept=[]"
expect "odd names, files" "$(tree)" "./__proto__=p;./a b/'\$x=q;./constructor=c;./empty=;"
go "$OFF" >/dev/null
expect "odd names, off" "$(tree)" ""

fi

if is killed; then
# Killed at every step of a change, then again: as if it had not been.
crashes=0
try() { # BEFORE AFTER TREE
  local n
  for n in $(seq 200); do
    new
    go "$1" >/dev/null
    J "$2"
    { CRASH=$n node --require "$here/crash.js" "$here/drive.js" && return; } >/dev/null 2>&1
    crashes=$((crashes + 1))
    expect "killed at step $n of $1 -> $2" "$(drive) $(tree)" "kept=[] $3"
    go "$OFF" >/dev/null
    expect "and off after step $n of $1 -> $2" "$(tree)" ""
  done
  expect "the change ends" "" never
}
tree_of() { new; go "$1" >/dev/null; tree; }
TF=$(tree_of "$F") TL=$(tree_of "$L")
try "$OFF" "$V1" "$IN1"; echo "killed $crashes times so far"
try "$V1" "$V2" "$IN2"; echo "killed $crashes times so far"
try "$V1" "$OFF" ""; echo "killed $crashes times so far"
try "$L" "$F" "$TF"; echo "killed $crashes times so far"
try "$F" "$L" "$TL"

# Killed at every step of "use mine": nothing is lost, and it is not done later by itself.
for off in "" 1; do
  for n in $(seq 100); do
    new
    go "$V1" >/dev/null
    echo mine >.claude/CLAUDE.md
    want=$V2
    [ -z "$off" ] || want=$OFF
    go "$want" >/dev/null
    h=$(seen .claude/CLAUDE.md)
    { CRASH=$n node --require "$here/crash.js" "$here/drive.js" replace .claude/CLAUDE.md "$h" && break; } >/dev/null 2>&1
    crashes=$((crashes + 1))
    after=$(drive)
    if [ "$(cat .claude/CLAUDE.md 2>/dev/null)" = mine ]; then
      case $after in *.claude/CLAUDE.md:changed*) ;; *) expect "use mine killed at $n, still named" "$after" changed ;; esac
    else
      expect "use mine killed at $n, done" "$(cat .claude/CLAUDE.md 2>/dev/null)" "$([ -n "$off" ] || echo two)"
      expect "use mine killed at $n, the old one" "$(cat .kaw/setup/replaced/.claude/CLAUDE.md)" mine
    fi
  done
done
echo "killed $crashes times"
fi

if is full && [ -d /small ]; then
  export HOME=/small
  rm -rf /small/* /small/.[a-z]*
  cd /small || exit 1
  BIG=$(head -c 300000 /dev/zero | tr '\0' x)
  W="{\"files\":{\".claude/CLAUDE.md\":{\"content\":\"$BIG\"},\".local/bin/hi\":{\"content\":\"new\"}}}"
  fill() { dd if=/dev/zero of=/small/fill$1 bs=1k 2>/dev/null; }
  expect "small disk" "$(go "$V1")" "kept=[]"
  fill 1
  expect "full" "$(go "$W" 2>/dev/null)" "kept=[] full"
  expect "full: what is taken out goes, nothing arrives half" "$(tree)" "./.claude/CLAUDE.md=one ;./.local/bin/hi=#!/bin/sh echo hi ;"
  expect "full, files can be taken out" "$(go "$OFF" 2>/dev/null | sed 's/ full//') $(tree)" "kept=[] "
  fill 2
  expect "full when they arrive" "$(go "$V1" 2>/dev/null)" "kept=[] full"
  expect "full when they arrive, nothing half" "$(tree)" ""
  rm -f fill1 fill2
  expect "room again" "$(go "$V1") $(tree)" "kept=[] $IN1"
  echo mine >.claude/CLAUDE.md
  go "$V2" >/dev/null
  h=$(seen .claude/CLAUDE.md)
  fill 1
  expect "use mine on a full disk" "$(drive replace .claude/CLAUDE.md "$h" 2>/dev/null | grep -o full)" full
  expect "use mine on a full disk loses nothing" "$(cat .claude/CLAUDE.md)" mine
  rm -f fill1
  expect "and is not done later" "$(drive) $(cat .claude/CLAUDE.md)" "kept=[.claude/CLAUDE.md:changed] mine"
elif is full; then
  echo "no /small: a full disk is not tried"
  failed=1
fi

echo "$checks checks"
exit $failed
