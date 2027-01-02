# syntax=docker/dockerfile:1
# Workspace image: Paseo plus the coding harnesses, see docs/design.md "Image contract".
# linux/amd64 only (the omp binary below), and it must run without AVX2: test/no-avx2.sh.
FROM ghcr.io/getpaseo/paseo:0.22.2@sha256:163ddb560fd4ba411873ce1da1f211a044ca76b2e163b3523a1e59d2c0ad2110
# GitHub links the package to this repository; the base image's label names its own.
LABEL org.opencontainers.image.source=https://github.com/lhns/kube-agent-workspaces

ARG CLAUDE_CODE_VERSION=2.1.354
ARG CODEX_VERSION=0.179.0
ARG OPENCODE_VERSION=2.6.6
ARG OMP_VERSION=19.8.8
# The release asset's digest; change together with OMP_VERSION.
ARG OMP_SHA256=a6a53f1c4f9df12cb8d0b26ab323add15ac4e8fb8e1f1f35edfeb81c00d5608b
ARG GH_VERSION=2.108.0
# Of the linux_amd64 archive, from the release's checksums file; change together with GH_VERSION.
ARG GH_SHA256=09e70fd99387e52be0194131aafbac111d3404970ccc0a936f77654bba5f691e
# Installs other languages into the home directory. The digest is the binary's, from the
# release's SHASUMS256.txt; change together with MISE_VERSION.
ARG MISE_VERSION=2026.12.10
ARG MISE_SHA256=9de5b9bcd0b7e06762581ec0294a6b3bca49da30833a63256287a6ef87572470

RUN apt-get update \
 && apt-get install -y --no-install-recommends bubblewrap ca-certificates curl git openssh-client ripgrep \
      build-essential jq unzip xz-utils python3 python3-dev python3-pip python3-venv \
 && rm -rf /var/lib/apt/lists/*

# Root-owned and outside the volumes, so the agent can't change its own harness.
# The installers run the harnesses, which write to HOME and the base image's XDG
# directories: point both away so nothing root-owned ends up in /home/paseo.
RUN mkdir /tmp/install \
 && env -u XDG_CONFIG_HOME -u XDG_DATA_HOME -u XDG_STATE_HOME -u XDG_CACHE_HOME \
      -u CLAUDE_CONFIG_DIR -u CODEX_HOME HOME=/tmp/install TMPDIR=/tmp/install \
      npm install -g --prefix /opt/harness --no-audit --no-fund \
      "@anthropic-ai/claude-code@${CLAUDE_CODE_VERSION}" \
      "@openai/codex@${CODEX_VERSION}" \
      "@opencode/cli@${OPENCODE_VERSION}" \
 && rm -rf /tmp/install \
 # npm brings OpenCode for four Linux variants, and its installer picks one by the CPU of the
 # build machine. Always take the one that runs without AVX2, and drop the rest.
 && cd /opt/harness/lib/node_modules/@opencode/cli \
 && cp --remove-destination node_modules/@opencode/cli-linux-x64-baseline/bin/opencode bin/opencode.exe \
 && rm -rf node_modules/@opencode/cli-linux-* \
 && for name in claude codex opencode omp; do ln -s "/opt/harness/bin/$name" "/usr/local/bin/$name"; done

ADD --checksum=sha256:${OMP_SHA256} --chmod=0755 \
    https://github.com/can1357/oh-my-pi/releases/download/v${OMP_VERSION}/omp-linux-x64 /opt/harness/bin/omp

ADD --checksum=sha256:${MISE_SHA256} --chmod=0755 \
    https://github.com/jdx/mise/releases/download/v${MISE_VERSION}/mise-v${MISE_VERSION}-linux-x64 /usr/local/bin/mise

# What the user installs comes before the system's, so that a chosen version wins, but not
# before the harnesses and their tools: links to those are first on PATH. The server and Codex
# are JavaScript and keep the image's Node, so that a user's can't break the sandbox.
RUN sed -i '1s|^#!/usr/bin/env node$|#!/usr/local/bin/node|' /opt/harness/lib/node_modules/@openai/codex/bin/codex.js \
 && sed -i '1s|^#!/usr/bin/env -S node |#!/usr/local/bin/node |' /opt/paseo/packages/cli/bin/paseo \
 && sed -i 's|\bnode "$entry"|/usr/local/bin/node "$entry"|' /usr/local/bin/paseo-docker-entrypoint \
 && head -1 /opt/harness/lib/node_modules/@openai/codex/bin/codex.js | grep -q '^#!/usr/local/bin/node$' \
 && head -1 /opt/paseo/packages/cli/bin/paseo | grep -q '^#!/usr/local/bin/node ' \
 && [ "$(grep -c '/usr/local/bin/node "$entry"' /usr/local/bin/paseo-docker-entrypoint)" = 2 ] \
 && mkdir /opt/harness/path \
 && for name in claude codex opencode omp paseo gh mise; do ln -s "/usr/local/bin/$name" "/opt/harness/path/$name"; done \
 # A login shell sets PATH anew.
 && echo 'PATH="/opt/harness/path:$HOME/.local/bin:$HOME/.local/share/mise/shims:$PATH"' > /etc/profile.d/kaw.sh \
 # A placeholder, so that the agent can commit: the user's own setting and the GitHub sign-in
 # (kaw-github-login) go before it.
 && git config --system user.name "Sandbox agent" \
 && git config --system user.email "agent@sandbox.invalid"

# The base's entrypoint runs as root and takes commands by name: it keeps the entrypoint's
# system PATH, finds its shell without PATH, and gives the user's PATH to what it starts.
RUN f=/usr/local/bin/paseo-docker-entrypoint \
 && sed -i -e '1s|^#!/usr/bin/env bash$|#!/bin/bash|' \
      -e 's|^set -euo pipefail$|&\nuser_path=${KAW_PATH:-$PATH}; unset KAW_PATH|' \
      -e 's|exec gosu paseo |exec gosu paseo env "PATH=$user_path" |' \
      -e 's|^\( *\)exec "$@"|\1exec env "PATH=$user_path" "$@"|' \
      -e 's|^exec /usr/local/bin/node |exec env "PATH=$user_path" /usr/local/bin/node |' "$f" \
 && head -1 "$f" | grep -q '^#!/bin/bash$' \
 && grep -q '^user_path=' "$f" \
 && [ "$(grep -c 'exec gosu paseo env "PATH=$user_path" ' "$f")" = 2 ] \
 && [ "$(grep -c '^ *exec env "PATH=$user_path" ' "$f")" = 2 ] \
 && [ "$(grep -c '^ *exec ' "$f")" = 4 ]
# Docker runs the health check as the container's user, root by default: none of the user's
# commands or curl settings. Kubernetes ignores it.
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s \
  CMD /usr/bin/curl -q -fsS "http://127.0.0.1:${PASEO_LISTEN##*:}/api/health" >/dev/null || exit 1

# The GitHub CLI. In a sandbox it has a stand-in for the token of the Git account chosen for it,
# as git has for other servers (kaw-git-credential); names for commits come from /etc/kaw/git
# where the platform mounts them (ADR 0035). Unpacked as root in one layer, so the archive
# doesn't stay.
RUN curl -fsSL -o /tmp/gh.tar.gz "https://github.com/cli/cli/releases/download/v${GH_VERSION}/gh_${GH_VERSION}_linux_amd64.tar.gz" \
 && echo "${GH_SHA256}  /tmp/gh.tar.gz" | sha256sum -c - \
 && tar -xzf /tmp/gh.tar.gz -C /usr/local/bin --strip-components=2 --no-same-owner "gh_${GH_VERSION}_linux_amd64/bin/gh" \
 && rm /tmp/gh.tar.gz \
 && git config --system credential.https://github.com.helper '!/usr/local/bin/gh auth git-credential' \
 && git config --system credential.helper '!/usr/local/bin/kaw-git-credential' \
 && git config --system include.path /etc/kaw/git/config \
 && git config --system --add url.https://github.com/.insteadOf git@github.com: \
 && git config --system --add url.https://github.com/.insteadOf ssh://git@github.com/

RUN writable=$(find /opt/harness ! -type l \( ! -user root -o -perm /022 \) -print) \
 && if [ -n "$writable" ]; then echo "not root-only: $writable"; exit 1; fi

# Created first: COPY --chmod would otherwise apply the file mode to the new directory too.
RUN mkdir -p /etc/codex /etc/kaw /etc/claude-code /etc/opencode
COPY --chmod=0644 codex-config.toml /etc/kaw/codex-config.toml
# Each harness reads the notes about the sandbox from a system-wide place, so that no file of
# the user's is written. omp has none: omp-notes.js.
COPY --chmod=0644 agent-notes.md /etc/kaw/agent-notes.md
COPY --chmod=0644 agent-notes.md /etc/claude-code/CLAUDE.md
COPY --chmod=0644 opencode-managed.json /etc/opencode/opencode.json
RUN { echo 'developer_instructions = """'; cat /etc/kaw/agent-notes.md; echo '"""'; cat /etc/kaw/codex-config.toml; } > /etc/codex/config.toml \
 && rm /etc/kaw/codex-config.toml
COPY --chmod=0644 paseo-config.json /etc/kaw/paseo-config.json
COPY --chmod=0644 omp.yml /etc/kaw/omp.yml
# account-sign-in.js is the chart's sign-in service, which runs this image with another command.
COPY --chmod=0644 paseo-setup.js litellm-setup.js omp-litellm.js omp-notes.js java-proxy.js account-sign-in.js github-logout.sh accounts-live.sh accounts-live.js projects.sh projects.js setup.js setup-wanted.sh /etc/kaw/
COPY --chmod=0755 entrypoint.sh /usr/local/bin/kaw-entrypoint
COPY --chmod=0755 kaw-git-credential /usr/local/bin/kaw-git-credential

# Relay off, and speech off (dictation downloads a model on first start).
# Harness self-updates off; Codex's switch is in codex-config.toml, omp's in omp.yml.
ENV PATH=/opt/harness/path:/home/paseo/.local/bin:/home/paseo/.local/share/mise/shims:$PATH \
    PASEO_RELAY_ENABLED=false \
    PASEO_DICTATION_ENABLED=false \
    PASEO_VOICE_MODE_ENABLED=false \
    DISABLE_UPDATES=1 \
    GH_NO_UPDATE_NOTIFIER=1 \
    GH_NO_EXTENSION_UPDATE_NOTIFIER=1 \
    GH_TELEMETRY=false \
    OPENCODE_DISABLE_AUTOUPDATE=true \
    PI_CONFIG_FILES=/etc/kaw/omp.yml \
    OPENCODE_CONFIG=/home/paseo/.kaw/opencode.json

ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/kaw-entrypoint"]
