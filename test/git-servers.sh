#!/usr/bin/env bash
# What a sandbox's proxy lets through to Git servers that users opened (ADR 0035), with the real
# iron-proxy and the file the controller renders. Needs docker, go, openssl and the internet
# (codeberg.org). Everything it creates is named kaw-git-lab*.
set -euo pipefail
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")/.." && { pwd -W 2>/dev/null || pwd; })
image=ironsh/iron-proxy:0.65.0@sha256:f27364d022e255a3454f997679f1d8a0eb103eeac56bd58735e20a46ac9488fe
tools=python:3.11
p=kaw-git-lab
subnet=10.231.78 # private, so that the proxy refuses it unless listed
server=$subnet.50
other=$subnet.51 # private and not listed
# A path that programs of Windows take too, as openssl and go there are.
dir=$(mktemp -d)
dir=$(cd "$dir" && { pwd -W 2>/dev/null || pwd; })

clean() {
  docker rm -f -v $p-dns $p-server $p-inside $p-proxy $p-client >/dev/null 2>&1 || true
  docker network rm $p >/dev/null 2>&1 || true
  docker volume rm $p >/dev/null 2>&1 || true
  rm -rf "$dir"
}
trap clean EXIT
clean
mkdir -p "$dir"

# Two CAs: the proxy's, which the client trusts, and the private server's own.
cert() { # NAME CN
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 2 -subj "/CN=$2" \
    -addext "basicConstraints=critical,CA:TRUE" -addext "keyUsage=critical,keyCertSign" -keyout "$dir/$1.key" -out "$dir/$1.crt" 2>/dev/null
}
cert ca "kaw-git-lab proxy"
cert git-ca "kaw-git-lab server CA"
openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -subj /CN=git.lab -keyout "$dir/server.key" -out "$dir/server.csr" 2>/dev/null
printf 'subjectAltName=DNS:git.lab\n' >"$dir/san"
openssl x509 -req -in "$dir/server.csr" -CA "$dir/git-ca.crt" -CAkey "$dir/git-ca.key" -CAcreateserial -days 2 -extfile "$dir/san" -out "$dir/server.crt" 2>/dev/null
chmod 644 "$dir"/*
(cd "$here" && KAW_LAB_DIR="$dir" KAW_LAB_ADDRESS=$server go test -count=1 -run TestWriteGitLabConfig ./internal/render >/dev/null)

docker network create --subnet $subnet.0/24 $p >/dev/null
docker volume create $p >/dev/null
# The files go into a volume: a bind mount from Windows has no usable owners for the proxy.
docker run -d --name $p-dns --network $p --ip $subnet.53 --cpus 1 --memory 256m -e INSIDE=$server -e OTHER=$other -v $p:/certs $tools sleep 3600 >/dev/null
docker cp "$here/test/git-servers/lab.py" $p-dns:/lab.py
for f in ca.crt ca.key git-ca.crt git-ca.pem server.crt server.key tls.yaml; do docker cp "$dir/$f" $p-dns:/certs/$f; done
docker exec $p-dns sh -c 'chmod 644 /certs/*'
docker exec -d $p-dns sh -c 'python3 /lab.py dns >/tmp/dns.log 2>&1'

docker run -d --name $p-server --network $p --ip $server --cpus 1 --memory 512m -v $p:/certs:ro $tools sh -c '
  git init -q --bare /srv/git/team/repo.git && git -C /srv/git/team/repo.git config http.receivepack true
  git init -q -b main /tmp/w && cd /tmp/w && echo private >README && git add . &&
  git -c user.name=t -c user.email=t@example.com commit -qm start && git push -q /srv/git/team/repo.git main
  git -C /srv/git/team/repo.git symbolic-ref HEAD refs/heads/main
  sleep 3600' >/dev/null
docker cp "$here/test/git-servers/lab.py" $p-server:/lab.py
for _ in $(seq 30); do docker exec $p-server test -s /srv/git/team/repo.git/refs/heads/main 2>/dev/null && break; sleep 1; done
docker exec -d $p-server sh -c 'python3 /lab.py git >/tmp/git.log 2>&1'

docker run -d --name $p-inside --network $p --ip $other --cpus 1 --memory 256m $tools sleep 3600 >/dev/null
docker cp "$here/test/git-servers/lab.py" $p-inside:/lab.py
docker exec -d $p-inside sh -c 'python3 /lab.py inside >/tmp/inside.log 2>&1'

proxy() { # [SSL_CERT_DIR]
  docker rm -f $p-proxy >/dev/null 2>&1 || true
  docker run -d --name $p-proxy --network $p --network-alias proxy --dns $subnet.53 --cpus 1 --memory 512m \
    -e "SSL_CERT_DIR=${1-/etc/ssl/certs:/certs-git}" -v $p:/config:ro -v $p:/ca:ro -v $p:/certs-git:ro $image -config /config/tls.yaml >/dev/null
  sleep 3
  docker inspect -f '{{.State.Running}}' $p-proxy | grep -q true || { docker logs $p-proxy; exit 1; }
}
proxy
docker run -d --name $p-client --network $p --cpus 1 --memory 512m -v $p:/certs:ro \
  -e HTTPS_PROXY=http://proxy:8080 -e HTTP_PROXY=http://proxy:8080 -e SSL_CERT_FILE=/certs/ca.crt -e GIT_SSL_CAINFO=/certs/ca.crt \
  -e CURL_CA_BUNDLE=/certs/ca.crt -e GIT_TERMINAL_PROMPT=0 $tools sleep 3600 >/dev/null

fails=0
run() { docker exec $p-client sh -c "$1" 2>&1; }
ok() { # WHAT COMMAND
  local out
  if out=$(run "$2"); then echo "ok    $1"; else echo "FAIL  $1: $out"; fails=$((fails + 1)); fi
}
refused() { # WHAT PATTERN COMMAND: it fails, and says so
  local out
  if out=$(run "$3"); then echo "FAIL  $1 went through: $(head -c 300 <<<"$out")"; fails=$((fails + 1))
  elif grep -qE "$2" <<<"$out"; then echo "ok    $1 ($(grep -E "$2" <<<"$out" | head -1 | cut -c1-110))"
  else echo "FAIL  $1: $out"; fails=$((fails + 1)); fi
}
code() { # WHAT WANTED CURL_ARGS
  local got
  got=$(run "curl -s -o /dev/null --path-as-is -w '%{http_code} %{http_connect}' --max-time 30 $3") || true
  if [[ " $2 " == *" ${got%% *} "* || ${got%% *} == 000 && " $2 " == *" ${got##* } "* ]]; then echo "ok    $1 ($got)"; else echo "FAIL  $1: $got, wanted $2"; fails=$((fails + 1)); fi
}

public=https://codeberg.org/forgejo/governance.git
ok "clone from a public server" "git clone -q --depth 1 $public /tmp/public"
ok "fetch there" "git -C /tmp/public fetch -q"
ok "clone from the listed private server, with its CA and port" "git clone -q https://git.lab:3443/team/repo.git /tmp/private && grep -q private /tmp/private/README"
code "push to the public server" 403 "-XPOST https://codeberg.org/forgejo/governance.git/git-receive-pack"
refused "push to the private server, which would take it" 'returned error: 403' \
  "cd /tmp/private && git -c user.name=t -c user.email=t@example.com commit -qm x --allow-empty && git push origin main"
code "asking what a push would, without pushing" 200 "'https://git.lab:3443/team/repo.git/info/refs?service=git-receive-pack'"
code "the API" 403 https://codeberg.org/api/v1/repos/search
code "a web page" 403 https://codeberg.org/forgejo/governance
code "git LFS" 403 -XPOST\ https://git.lab:3443/team/repo.git/info/lfs/objects/batch
code "another method" 403 -XPUT\ https://git.lab:3443/team/repo.git/git-upload-pack
code "another port of an opened host" 403 https://codeberg.org:8443/a/b/info/refs
code "port 443 of a server listed on another" 403 https://git.lab/team/repo.git/info/refs
code "plain HTTP" 403 "-x http://proxy:8080 http://codeberg.org/a/b/info/refs"
code "another host" 403 https://gitlab.com/a/b/info/refs
code "a subdomain of an opened host" 403 https://docs.codeberg.org/a/b/info/refs
code "no folder" 403 https://git.lab:3443/info/refs
code "nine folders" 403 https://git.lab:3443/1/2/3/4/5/6/7/8/9/info/refs
for path in 'team/repo.git/info/refs/../../../../api' 'team/repo.git/git-receive-pack/../git-upload-pack' 'team/repo.git/git-receive-pack%2F..%2Fgit-upload-pack' \
  'team/%2e%2e/info/refs' 'team/repo.git/git-receive-pack;/git-upload-pack'; do
  docker exec $p-server sh -c ': >/tmp/git.log'
  got=$(run "curl -s -o /dev/null --path-as-is -w '%{http_code}' -XPOST 'https://git.lab:3443/$path'") || true
  if docker exec $p-server grep -q 'ARRIVED.*receive-pack[^;%]*$' /tmp/git.log; then echo "FAIL  $path reached receive-pack"; fails=$((fails + 1))
  else echo "ok    path $path ($got) $(docker exec $p-server sh -c 'grep -a ARRIVED /tmp/git.log | cut -c1-90' | head -1)"; fi
done
# A request inside the tunnel to one host that names another.
for other in gitlab.com priv.lab git.lab:3443; do
  code "Host $other inside a tunnel to codeberg.org" "403 400 421 502" "-H 'Host: $other' https://codeberg.org/api/v1/version"
done
docker exec $p-server sh -c ': >/tmp/git.log'
for name in priv.lab loop.lab zero.lab meta.lab both.lab map6.lab nat64.lab nat64b.lab six0.lab six1.lab; do
  code "$name, which leads inside" 502 "https://$name/team/repo.git/info/refs"
  # A 502 alone could be a connection that was tried and failed.
  if docker logs $p-proxy 2>&1 | grep -aF "\"host\":\"$name\",\"method\":\"GET\"" | grep -q upstream_deny_cidr; then
    echo "ok    $name was refused before it was dialled"
  else echo "FAIL  $name: not refused by the deny list"; fails=$((fails + 1)); fi
done
for i in 1 2 3 4; do run "curl -s -o /dev/null --max-time 30 https://flip.lab/team/repo.git/info/refs" >/dev/null || true; done
if docker exec $p-server grep -q ARRIVED /tmp/git.log || docker exec $p-inside grep -q ARRIVED /tmp/inside.log; then
  echo "FAIL  a name that leads inside arrived"; fails=$((fails + 1))
else echo "ok    none of them arrived"; fi
echo "--- what git says, for plugin/server/failure.ts"
run "git clone -q https://gitlab.com/a/b.git /tmp/x" || true
run "git clone -q https://codeberg.org/kaw-no-such-owner/absent.git /tmp/x" || true
run "git clone -q https://priv.lab/team/repo.git /tmp/x" || true

# Without the CA the listed server is not believed.
proxy /etc/ssl/certs
refused "the private server without its CA" 'error: 502' "git clone -q https://git.lab:3443/team/repo.git /tmp/y"

[ "$fails" = 0 ] || { docker logs --tail 60 $p-proxy | cut -c1-300; echo "$fails FAILED"; exit 1; }
echo PASS
