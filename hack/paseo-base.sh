#!/usr/bin/env bash
# Our fork of Paseo (ADR 0042) with patches/paseo and without our plugin, which takes half an hour to
# build. It is published from main under a tag of everything that goes into it, so other runs can
# take it from the registry.
# Needs IMAGE, and of the fork COMMIT and the VERSION of Paseo it is based on.
# Usage: hack/paseo-base.sh tag | find | build
#   tag    the tag for the inputs as they are here
#   find   prints the published image by digest, or nothing
#   build  builds it as $IMAGE:<tag>
set -euo pipefail
cd "$(dirname "$0")/.."

tag() {
  # The inputs: the patches, the fork, and these build steps.
  local sum
  sum=$({ echo "$VERSION $COMMIT"; sha256sum hack/paseo-base.sh patches/paseo/*; } | sha256sum)
  echo "$VERSION-base-${sum:0:16}"
}

case ${1:?tag, find or build} in
  tag) tag ;;
  find)
    # A registry that can't be asked is a base that isn't there.
    if digest=$(docker buildx imagetools inspect "$IMAGE:$(tag)" --format '{{.Manifest.Digest}}' 2>/dev/null); then
      echo "$IMAGE@$digest"
    fi
    ;;
  build)
    src=$(mktemp -d)
    git -C "$src" init -q
    git -C "$src" fetch -q --depth 1 https://github.com/lhns/paseo "$COMMIT"
    git -C "$src" checkout -q FETCH_HEAD
    # One by one: given all at once, some versions of git lose track of a file several of them change.
    for patch in "$PWD"/patches/paseo/*.patch; do git -C "$src" apply "$patch"; done
    # The type check needs more heap than Node takes on a small runner.
    sed -i '0,/^ENV ONNX/s//ENV NODE_OPTIONS=--max-old-space-size=6144\nENV ONNX/' "$src/docker/base/Dockerfile"
    docker build -t "$IMAGE:$(tag)" -f "$src/docker/base/Dockerfile" --build-arg "PASEO_VERSION=$VERSION" \
      --label "org.opencontainers.image.source=https://github.com/$GITHUB_REPOSITORY" \
      --label dev.kube-agent-workspaces.patched=true "$src"
    ;;
esac
