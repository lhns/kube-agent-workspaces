# syntax=docker/dockerfile:1
# The sandbox image for the second interface (ADR 0040): the workspace image of the same build,
# plus upstream's server, unchanged, without its web app.
ARG WORKSPACE_IMAGE
FROM ${WORKSPACE_IMAGE}
LABEL org.opencontainers.image.source=https://github.com/lhns/kube-agent-workspaces

# Of the release second-ui/web/UPSTREAM names; change them together. The digest of the archive is
# the release's own; the list of models is the file of the tagged commit.
ARG T3_VERSION=0.1.18
ARG T3_SHA256=f0e117ca1fd9319a6161db432f99db7f51ef26d59e1efdb5dd3001eab97f75b2
ARG T3_COMMIT=54edf6af83e72fefa86c2977afdd762b9075101c
ARG MODELS_SHA256=8406f12130cb6db7f4dd29ae2df61a059166845ddcc0cbda2f80c83becb0cf78

USER root
RUN curl -q -fsSL -o /tmp/server.tar.gz "https://github.com/pingdotgg/t3code/releases/download/v${T3_VERSION}/t3-${T3_VERSION}-linux-x64.tar.gz" \
 && echo "${T3_SHA256}  /tmp/server.tar.gz" | sha256sum -c - \
 && mkdir -p /opt/second-ui /etc/t3code \
 && tar -xzf /tmp/server.tar.gz -C /opt/second-ui --strip-components=1 --no-same-owner --exclude='t3-linux-x64/client' \
 && rm /tmp/server.tar.gz \
 && curl -q -fsSL -o /opt/second-ui/model-manifest.json "https://raw.githubusercontent.com/pingdotgg/t3code/${T3_COMMIT}/apps/server/src/provider/model-manifest.json" \
 && echo "${MODELS_SHA256}  /opt/second-ui/model-manifest.json" | sha256sum -c -

# Read by the server only; an agent can replace the server, so it is tidiness, not a boundary.
COPY --chmod=0644 policy.json /etc/t3code/policy.json
COPY --chmod=0755 run add-project /opt/second-ui/
COPY --chmod=0644 setup.js same-projects.js /opt/second-ui/

RUN chmod -R go-w /opt/second-ui \
 && writable=$(find /opt/second-ui ! -type l \( ! -user root -o -perm /022 \) -print) \
 && if [ -n "$writable" ]; then echo "not root-only: $writable"; exit 1; fi
