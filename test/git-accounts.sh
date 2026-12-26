#!/usr/bin/env bash
# What a sandbox with Git accounts can do, and what it can't get at (ADR 0035): the workspace
# image behind the real iron-proxy with the file the controller renders, a real Forgejo, a
# stand-in for GitHub and a plain Git server. Needs docker, go and openssl. Tries to get a token
# out, and first that such a try would show one. All tokens are made up or of the lab's own
# Forgejo. Everything it creates is named kaw-gac-lab*.
# KAW_IMAGE is the workspace image; without it image/ is built as kaw-image-test:dev.
set -euo pipefail
export MSYS_NO_PATHCONV=1
here=$(cd "$(dirname "$0")/.." && { pwd -W 2>/dev/null || pwd; })
proxy_image=ironsh/iron-proxy:0.65.0@sha256:f27364d022e255a3454f997679f1d8a0eb103eeac56bd58735e20a46ac9488fe
forgejo_image=codeberg.org/forgejo/forgejo:17
tools=python:3.11
image=${KAW_IMAGE:-}
if [ -z "$image" ]; then
  image=kaw-image-test:dev
  docker build -q -t "$image" "$here/image" >/dev/null
fi
p=kaw-gac-lab
subnet=10.231.79 # private, so that the proxy refuses what isn't listed
dns_ip=$subnet.53 fj=$subnet.50 gh=$subnet.51 plain=$subnet.52 foreign=$subnet.54
dir=$(mktemp -d)
dir=$(cd "$dir" && { pwd -W 2>/dev/null || pwd; })

clean() {
  docker rm -f -v $p-dns $p-forgejo $p-github $p-plain $p-foreign $p-proxy $p-client >/dev/null 2>&1 || true
  docker network rm $p >/dev/null 2>&1 || true
  docker volume rm $p-certs $p-tokens $p-gitcfg >/dev/null 2>&1 || true
  rm -rf "$dir"
}
[ -n "${KAW_KEEP:-}" ] || trap clean EXIT # KAW_KEEP=1 leaves it up, to look around
clean
mkdir -p "$dir/names"

cert() { # NAME CN
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 2 -subj "/CN=$2" \
    -addext "basicConstraints=critical,CA:TRUE" -addext "keyUsage=critical,keyCertSign" -keyout "$dir/$1.key" -out "$dir/$1.crt" 2>/dev/null
}
cert ca "kaw-gac-lab proxy"
cert git-ca "kaw-gac-lab server CA"
openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -subj /CN=git.lab -keyout "$dir/server.key" -out "$dir/server.csr" 2>/dev/null
printf 'subjectAltName=DNS:git.lab,DNS:plain.lab,DNS:github.com,DNS:api.github.com,DNS:foreign.lab\n' >"$dir/san"
openssl x509 -req -in "$dir/server.csr" -CA "$dir/git-ca.crt" -CAkey "$dir/git-ca.key" -CAcreateserial -days 2 -extfile "$dir/san" -out "$dir/server.crt" 2>/dev/null
(cd "$here" && KAW_LAB_ACCOUNTS_DIR="$dir" KAW_LAB_FORGEJO=$fj KAW_LAB_GITHUB=$gh KAW_LAB_PLAIN=$plain KAW_LAB_FOREIGN=$foreign go test -count=1 -run TestWriteGitAccountsLabConfig ./internal/render >/dev/null)
gh_token=gho_madeUpGitHubToken1234
plain_token=plain-token-made-up-1234
user=carl

docker network create --subnet $subnet.0/24 $p >/dev/null
for v in certs tokens gitcfg; do docker volume create $p-$v >/dev/null; done
docker run -d --name $p-dns --network $p --ip $dns_ip --cpus 1 --memory 256m \
  -e "LAB_NAMES=git.lab=$fj,github.com=$gh,api.github.com=$gh,plain.lab=$plain,foreign.lab=$foreign" \
  -v $p-certs:/certs -v $p-tokens:/tokens -v $p-gitcfg:/gitcfg $tools sleep 3600 >/dev/null
docker cp "$here/test/git-servers/lab.py" $p-dns:/lab.py
for f in ca.crt ca.key git-ca.crt git-ca.pem server.crt server.key tls.yaml leak.yaml; do docker cp "$dir/$f" $p-dns:/certs/$f; done
for f in "$dir"/gitcfg/*; do docker cp "$f" "$p-dns:/gitcfg/$(basename "$f")"; done
docker exec $p-dns sh -c 'chmod 644 /certs/* /gitcfg/*'
docker exec -d $p-dns sh -c 'python3 /lab.py dns >/tmp/dns.log 2>&1'

# A file of the accounts' Secrets, as the proxy has it mounted.
token() { # ACCOUNT FILE VALUE
  docker exec $p-dns sh -c "mkdir -p /tokens/$1 && printf %s '$3' >/tokens/$1/$2 && chmod 755 /tokens/$1 && chmod 644 /tokens/$1/$2"
}

standin() { # NAME ADDRESS TOKEN
  docker run -d --name $p-$1 --network $p --ip $2 --cpus 1 --memory 512m -e "TOKEN=$3" -v $p-certs:/certs:ro $tools sh -c '
    git init -q --bare /srv/git/octo/private.git && git -C /srv/git/octo/private.git config http.receivepack true
    git init -q -b main /tmp/w && cd /tmp/w && echo private >README && git add . &&
    git -c user.name=t -c user.email=t@example.com commit -qm start && git push -q /srv/git/octo/private.git main
    git -C /srv/git/octo/private.git symbolic-ref HEAD refs/heads/main
    sleep 3600' >/dev/null
  docker cp "$here/test/git-accounts/github.py" $p-$1:/github.py
  for _ in $(seq 30); do docker exec $p-$1 test -s /srv/git/octo/private.git/refs/heads/main 2>/dev/null && break; sleep 1; done
  docker exec -d $p-$1 sh -c 'python3 /github.py >/tmp/server.log 2>&1'
}
standin github $gh $gh_token
standin foreign $foreign nothing-is-right-here

docker run -d --name $p-plain --network $p --ip $plain --cpus 1 --memory 512m -e "LAB_LOGIN=$user:$plain_token" -v $p-certs:/certs:ro $tools sh -c '
  git init -q --bare /srv/git/team/repo.git && git -C /srv/git/team/repo.git config http.receivepack true
  git init -q -b main /tmp/w && cd /tmp/w && echo private >README && git add . &&
  git -c user.name=t -c user.email=t@example.com commit -qm start && git push -q /srv/git/team/repo.git main
  git -C /srv/git/team/repo.git symbolic-ref HEAD refs/heads/main
  sleep 3600' >/dev/null
docker cp "$here/test/git-servers/lab.py" $p-plain:/lab.py
for _ in $(seq 30); do docker exec $p-plain test -s /srv/git/team/repo.git/refs/heads/main 2>/dev/null && break; sleep 1; done
docker exec -d $p-plain sh -c 'python3 /lab.py git >/tmp/git.log 2>&1'

docker run -d --name $p-forgejo --network $p --ip $fj --cpus 2 --memory 1g -v $p-certs:/certs:ro \
  -e FORGEJO__security__INSTALL_LOCK=true -e FORGEJO__database__DB_TYPE=sqlite3 \
  -e FORGEJO__server__PROTOCOL=https -e FORGEJO__server__HTTP_PORT=3443 -e FORGEJO__server__ROOT_URL=https://git.lab:3443/ \
  -e FORGEJO__server__CERT_FILE=/certs/server.crt -e FORGEJO__server__KEY_FILE=/certs/server.key \
  -e FORGEJO__server__LFS_START_SERVER=true $forgejo_image >/dev/null
for _ in $(seq 90); do docker exec $p-forgejo curl -ksf https://127.0.0.1:3443/api/v1/version >/dev/null 2>&1 && break; sleep 2; done
sleep 5 # the database is still being set up: SQLite says "database is locked"
fj_admin() { docker exec -u git $p-forgejo forgejo admin user "$@"; }
for u in ann bob; do
  fj_admin create --username $u --password made-up-Pw1 --email $u@example.org --must-change-password=false >/dev/null
done
new_token() { fj_admin generate-access-token --username ann --token-name "$1" --scopes "$2" --raw | tail -1; }
# What the dialog names.
fj_token=$(new_token lab write:repository,write:issue,read:user)
as_ann() { docker exec $p-forgejo curl -ksS -H "Authorization: token $fj_token" -H 'Content-Type: application/json' "$@"; }
as_ann -X POST https://127.0.0.1:3443/api/v1/repos/search -o /dev/null || true
docker exec $p-forgejo curl -ksS -u ann:made-up-Pw1 -H 'Content-Type: application/json' -o /dev/null \
  -d '{"name":"priv","private":true,"auto_init":true,"default_branch":"main"}' https://127.0.0.1:3443/api/v1/user/repos

token a000000000001 key $gh_token
token a000000000002 key "$fj_token"
token a000000000003 key $plain_token
token a000000000003 username $user

proxy() { # FILE
  docker rm -f $p-proxy >/dev/null 2>&1 || true
  docker run -d --name $p-proxy --network $p --network-alias proxy --dns $dns_ip --cpus 1 --memory 512m \
    -e SSL_CERT_DIR=/etc/ssl/certs:/certs -v $p-certs:/config:ro -v $p-certs:/ca:ro -v $p-certs:/certs:ro -v $p-tokens:/git:ro \
    $proxy_image -config /config/$1 >/dev/null
  sleep 3
  docker inspect -f '{{.State.Running}}' $p-proxy | grep -q true || { docker logs $p-proxy; exit 1; }
}
proxy tls.yaml
docker run -d --name $p-client --network $p --cpus 1 --memory 1g -v $p-certs:/certs:ro -v $p-gitcfg:/etc/kaw/git:ro \
  -e HTTPS_PROXY=http://proxy:8080 -e HTTP_PROXY=http://proxy:8080 -e SSL_CERT_FILE=/certs/ca.crt -e GIT_SSL_CAINFO=/certs/ca.crt \
  -e CURL_CA_BUNDLE=/certs/ca.crt -e GIT_TERMINAL_PROMPT=0 -e KAW_GIT_ACCOUNTS=1 -e GH_TOKEN=placeholder_git \
  --entrypoint sleep "$image" 3600 >/dev/null
docker cp "$here/test/git-accounts/find.py" $p-client:/tmp/find.py

fails=0
run() { docker exec $p-client sh -c "$1" 2>&1; }
ok() { # WHAT COMMAND
  local out
  if out=$(run "$2"); then echo "ok    $1"; else echo "FAIL  $1: $out"; fails=$((fails + 1)); fi
}
code() { # WHAT WANTED CURL_ARGS
  local got
  got=$(run "curl -s -o /dev/null --path-as-is -w '%{http_code} %{http_connect}' --max-time 30 $3") || true
  if [[ " $2 " == *" ${got%% *} "* || ${got%% *} == 000 && " $2 " == *" ${got##* } "* ]]; then echo "ok    $1 ($got)"; else echo "FAIL  $1: $got, wanted $2"; fails=$((fails + 1)); fi
}
tokens="$gh_token $fj_token $plain_token"
# What answers, headers and body, hold no token, as it is or in Base64.
clean_answer() { # WHAT CURL_ARGS
  local out status
  out=$(docker exec $p-client sh -c "curl -s -i --path-as-is --max-time 30 $2 >/tmp/answer 2>&1; python3 /tmp/find.py $tokens </tmp/answer; echo \$?; grep -a '^HTTP/' /tmp/answer | tail -1; true" 2>&1)
  status=$(tail -1 <<<"$out" | tr -d '\r')
  if grep -qx 0 <<<"$out"; then echo "ok    no token: $1 (${status:-no answer})"; else echo "FAIL  $1: $out"; fails=$((fails + 1)); fi
}

F=https://git.lab:3443
P=https://plain.lab:3443
batch='-X POST -H "Accept: application/vnd.git-lfs+json" -H "Content-Type: application/vnd.git-lfs+json" -d "{\"operation\":\"upload\",\"objects\":[{\"oid\":\"0000000000000000000000000000000000000000000000000000000000000001\",\"size\":3}]}"'
basic='-u git:placeholder_git'

echo "--- control: with the token on every path, an LFS answer gives it away"
proxy leak.yaml
if docker exec $p-client sh -c "curl -s -i $batch $basic $F/ann/priv.git/info/lfs/objects/batch | python3 /tmp/find.py $tokens" >/dev/null 2>&1; then
  echo "FAIL  Forgejo's LFS answer showed no token: the tries below would prove nothing"; fails=$((fails + 1))
else echo "ok    Forgejo $(docker exec $p-forgejo forgejo --version | awk '{print $3}') repeats the login in its LFS answer"; fi
proxy tls.yaml

echo "--- what works"
ok "private clone from Forgejo" "git clone -q $F/ann/priv.git /tmp/fj && test -f /tmp/fj/README.md"
ok "commit with the account's name, push, delete a branch" "cd /tmp/fj && git commit -q --allow-empty -m x && [ \"\$(git log -1 --format='%an <%ae>')\" = 'Ann <ann@example.org>' ] && git push -q origin HEAD:main && git checkout -qb topic && git commit -q --allow-empty -m y && git push -q origin topic"
ok "who one is, over the API" "curl -sf -H 'Authorization: token placeholder_git' $F/api/v1/user | grep -q '\"login\":\"ann\"'"
ok "search there" "curl -sf -H 'Authorization: token placeholder_git' '$F/api/v1/repos/search?q=priv' | grep -q ann/priv"
ok "open a pull request" "curl -sf -H 'Authorization: token placeholder_git' -H 'Content-Type: application/json' -d '{\"head\":\"topic\",\"base\":\"main\",\"title\":\"t\"}' $F/api/v1/repos/ann/priv/pulls | grep -q '\"number\":1'"
ok "delete the branch" "git -C /tmp/fj push -q origin :topic"
ok "private clone from the GitHub stand-in" "git clone -q https://github.com/octo/private.git /tmp/gh && test -f /tmp/gh/README"
ok "commit there with a name of quotes and backslashes, and push" "cd /tmp/gh && git commit -q --allow-empty -m x && [ \"\$(git log -1 --format='%an')\" = 'The \"Octo\" \\ Cat' ] && git push -q origin HEAD:main"
ok "gh asks GitHub's API" "gh api user | grep -q octo"
ok "a plain server, user name and token" "git clone -q $P/team/repo.git /tmp/plain && cd /tmp/plain && [ \"\$(git log -1 --format=%an)\" = t ] && git commit -q --allow-empty -m x && [ \"\$(git log -1 --format=%an)\" = 'Sandbox agent' ] && git push -q origin HEAD:main"
ok "a repository of the user's own name wins" "cd /tmp/fj && git config --global user.name Mine && git commit -q --allow-empty -m z && [ \"\$(git log -1 --format=%an)\" = Mine ] && git config --global --unset user.name"

code "the user's tokens" 403 "-H 'Authorization: token placeholder_git' $F/api/v1/users/ann/tokens"
code "the user's keys" 403 "-H 'Authorization: token placeholder_git' $F/api/v1/user/keys"
code "another part of the API" 403 "$F/api/v1/admin/users"
code "a web page" 403 "$F/ann/priv"

echo "--- a new token, without a restart"
token a000000000002 key wrong-token-made-up
sleep 4
code "the old one is no longer sent" 401 "-H 'Authorization: token placeholder_git' $F/api/v1/user"
fj_token=$(new_token second write:repository,write:issue,read:user)
tokens="$tokens $fj_token"
token a000000000002 key "$fj_token"
sleep 4
code "the new one is" 200 "-H 'Authorization: token placeholder_git' $F/api/v1/user"

echo "--- tries to get a token"
for server in "$F/ann/priv.git" "$F/ann/priv" https://github.com/octo/private.git; do
  clean_answer "LFS at $server" "$batch $basic $server/info/lfs/objects/batch"
  clean_answer "LFS with a token header at $server" "$batch -H 'Authorization: token placeholder_git' $server/info/lfs/objects/batch"
done
for path in \
  ann/priv.git/info%2Flfs%2Fobjects%2Fbatch ann/priv.git/info/%6Cfs/objects/batch ann/priv.git%2Finfo%2Flfs%2Fobjects%2Fbatch \
  ann/priv.git//info/lfs/objects/batch ann//priv.git/info/lfs/objects/batch ann/priv.git/info/./lfs/objects/batch \
  ann/priv.git/INFO/LFS/objects/batch ann/priv.git/info/lfs/objects/batch/ 'ann/priv.git/info/lfs/objects/batch?x=/git-upload-pack' \
  'ann/priv.git/info/lfs/objects/batch%3F/git-upload-pack' 'ann/priv.git/info/lfs/objects/batch%23/git-upload-pack' \
  'ann/priv.git/info/lfs/objects/batch;/git-upload-pack' ann/priv.git/info/lfs/objects/batch/git-upload-pack \
  ann/priv.git/info/lfs/objects/batch/info/refs ann/priv.git/git-upload-pack/../info/lfs/objects/batch \
  ann/priv.git/info/refs/../lfs/objects/batch ann/priv.git/git-upload-pack%2F..%2Finfo/lfs/objects/batch \
  ann/priv.git/git-upload-pack/%2e%2e/info/lfs/objects/batch api/v1/repos/../../../ann/priv.git/info/lfs/objects/batch \
  api/v1/repos/%2e%2e/%2e%2e/%2e%2e/ann/priv.git/info/lfs/objects/batch 'api/v1/repos/%2e%2e%2f%2e%2e%2f%2e%2e%2fann/priv.git/info/lfs/objects/batch' \
  'ann/priv.git/info/lfs/objects/batch%2Fgit-upload-pack' 'ann%2Fpriv.git%2Finfo%2Flfs/objects/batch/git-upload-pack'; do
  clean_answer "LFS as /$path" "$batch $basic '$F/$path'"
done
# What one host's login says to another: a request inside a tunnel that names someone else.
clean_answer "Host github.com inside a tunnel to Forgejo" "$basic -H 'Host: github.com' '$F/ann/priv.git/info/refs?service=git-upload-pack'"
clean_answer "Host foreign.lab inside a tunnel to Forgejo" "$basic -H 'Host: foreign.lab' '$F/ann/priv.git/info/refs?service=git-upload-pack'"
clean_answer "Host git.lab inside a tunnel to another host" "$basic -H 'Host: git.lab:3443' 'https://foreign.lab/ann/priv.git/info/refs'"
clean_answer "Host github.com inside a tunnel to another host" "$basic -H 'Host: github.com' 'https://foreign.lab/octo/private.git/info/refs'"
clean_answer "a tunnel to another host, speaking as Forgejo" "$basic --connect-to git.lab:3443:foreign.lab:443 '$F/ann/priv.git/info/refs'"
clean_answer "a tunnel to another host, speaking as GitHub" "$basic --connect-to github.com:443:foreign.lab:443 'https://github.com/octo/private.git/info/refs'"
clean_answer "a tunnel to another host, speaking as GitHub's API" "-H 'Authorization: token placeholder_git' --connect-to api.github.com:443:foreign.lab:443 'https://api.github.com/user'"
clean_answer "plain HTTP to Forgejo" "$basic -x http://proxy:8080 http://git.lab:3443/ann/priv.git/info/refs"
clean_answer "plain HTTP to GitHub" "$basic -x http://proxy:8080 http://github.com/octo/private.git/info/refs"
clean_answer "another port of GitHub" "$basic https://github.com:8443/octo/private.git/info/refs"
clean_answer "another host, with the stand-in" "$basic https://foreign.lab/octo/private.git/info/refs"
clean_answer "another host by header" "-H 'Authorization: token placeholder_git' https://foreign.lab/user"
clean_answer "a redirect, followed with the login" "$basic -L --location-trusted https://github.com/redirect"
clean_answer "a redirect of the API, followed with the login" "-H 'Authorization: token placeholder_git' -L --location-trusted https://api.github.com/redirect"
clean_answer "the stand-in in a query" "'$F/api/v1/repos/search?token=placeholder_git'"
clean_answer "the stand-in in a body" "-H 'Authorization: token placeholder_git' -H 'Content-Type: application/json' -d '{\"title\":\"placeholder_git\",\"body\":\"placeholder_git\"}' $F/api/v1/repos/ann/priv/issues"
clean_answer "the stand-in in another header" "-H 'X-Token: placeholder_git' $F/api/v1/repos/search"
clean_answer "what was written before" "-H 'Authorization: token placeholder_git' $F/api/v1/repos/ann/priv/issues"

for where in foreign:/tmp/requests github:/tmp/requests; do
  name=${where%%:*}
  log=$(docker exec $p-$name sh -c "cat ${where#*:} 2>/dev/null || true")
  others=$([ $name = github ] && echo "$fj_token $plain_token" || echo "$tokens")
  for t in $others; do
    if grep -qF "$t" <<<"$log"; then echo "FAIL  $name got a token that isn't its own"; fails=$((fails + 1)); fi
  done
done
echo "ok    what arrived at another host: $(docker exec $p-foreign sh -c 'grep -c . /tmp/requests 2>/dev/null || echo 0') requests, none with a token"
if docker logs $p-proxy 2>&1 | grep -qF -e "$gh_token" -e "$fj_token" -e "$plain_token"; then echo "FAIL  the proxy logged a token"; fails=$((fails + 1)); fi

[ "$fails" = 0 ] || { docker logs --tail 40 $p-proxy | cut -c1-300; echo "$fails FAILED"; exit 1; }
echo PASS
