#!/usr/bin/env bash
# Do the image's programs, and a Python that mise installs, run on a CPU without AVX2? In
# QEMU's emulation of one (Westmere), for CI. It covers each program's own start only, not the
# processes it starts and not gVisor: test/no-avx2.sh does, on such a node.
# Usage: test/no-avx2-emulated.sh IMAGE
set -euo pipefail
export MSYS_NO_PATHCONV=1
docker run --rm -i --user 0 --entrypoint bash "${1:?image}" -s <<'S'
set -euo pipefail
export HOME=/tmp/home && mkdir "$HOME" && cd /tmp
apt-get update -qq >/dev/null && apt-get install -y -qq qemu-user-static >/dev/null 2>&1
emulated() { timeout 120 qemu-x86_64-static -cpu Westmere "$@"; }
# The emulation must refuse what the CPU lacks, or it shows nothing.
echo 'int main() { __asm__("vpaddd %ymm0, %ymm1, %ymm2"); }' > avx2.c && gcc avx2.c -o avx2
if emulated ./avx2 >/dev/null 2>&1; then echo "FAIL: the emulated CPU runs AVX2"; exit 1; fi

# Installed on this CPU, as a sandbox may move from a node with AVX2 to one without.
mise use -g -q python@3.13 >mise.log 2>&1 || { cat mise.log; exit 1; }
codex=$(find /opt/harness/lib/node_modules/@openai -type f -path '*/bin/codex')
rg=$(find /opt/harness/lib/node_modules/@openai -type f -name rg)
failed=0
for program in /usr/local/bin/node "$(readlink -f /opt/harness/bin/claude)" "$codex" "$rg" \
  "$(readlink -f /opt/harness/bin/opencode)" /opt/harness/bin/omp /usr/local/bin/gh /usr/local/bin/mise \
  $(ls /opt/second-ui/t3 2>/dev/null); do
  if emulated "$program" --version >out 2>&1; then echo "ok: $program"; else
    echo "FAIL: $program: $(tail -c 300 out)"; failed=1
  fi
done
python=$(mise which python3)
if emulated "$python" -c 'import ctypes, hashlib, sqlite3, ssl; hashlib.sha256(b"x" * 1000000)' >out 2>&1; then
  echo "ok: $python"
else
  echo "FAIL: Python from mise: $(tail -c 300 out)"; failed=1
fi
exit $failed
S
echo PASS
