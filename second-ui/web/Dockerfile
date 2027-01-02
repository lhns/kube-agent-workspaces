# The web app of the second interface (ADR 0040): upstream's source at a pinned commit, with our
# changes (apply.mjs), built and served as static files.
# Context: this folder, and as "rules" the folder plugin/, whose rules without React or Paseo both
# interfaces use (docker build --build-context rules=plugin second-ui/web). Upstream's tooling runs in the build stage, which gets no secret.
FROM node:26.15.1-bookworm-slim@sha256:91800df00693b328158b9ed5ed77eb28d63afdba500fed37789eed57dc17e214 AS build
# The name users see; the icons are the files in ICONS.
ARG APP_NAME=Agents
ARG ICONS=icons
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates git && rm -rf /var/lib/apt/lists/*

# git checks what it gets against the commit.
COPY UPSTREAM /tmp/UPSTREAM
RUN commit=$(sed -n 's/^commit //p' /tmp/UPSTREAM) \
 && git init -q /src && cd /src \
 && git fetch -q --depth 1 https://github.com/pingdotgg/t3code "$commit" \
 && git checkout -q FETCH_HEAD \
 && [ "$(git rev-parse HEAD)" = "$commit" ]

RUN npm install -g --no-audit --no-fund pnpm@12.26.0 \
 && cd /src && pnpm install --frozen-lockfile --filter '@t3tools/web...'

# brand.mjs reads the built scripts with it.
RUN npm install --prefix /kaw --no-audit --no-fund --ignore-scripts acorn@8.15.0
COPY apply.mjs brand.mjs /kaw/
COPY package /kaw/package
COPY --from=rules client/api.ts client/model.ts /kaw/rules/client/
COPY --from=rules client/account/model.ts client/account/vendors.ts /kaw/rules/client/account/
COPY --from=rules client/signin/signin.ts /kaw/rules/client/signin/
COPY --from=rules client/setup/model.ts /kaw/rules/client/setup/
COPY --from=rules shared/project-rules.ts /kaw/rules/shared/
# Upstream's pictures and wordmark as they are, so that the check knows them, before ours take
# their place.
RUN mkdir /upstream \
 && cp -r /src/assets /src/apps/web/public /src/apps/web/src/components/t3WordmarkPath.ts /upstream/ \
 && APP_NAME="$APP_NAME" node /kaw/apply.mjs /src
COPY ${ICONS}/ /src/apps/web/public/
RUN cd /src/apps/web && VITE_HOSTED_APP_CHANNEL=latest T3CODE_WEB_SOURCEMAP=0 pnpm run build

RUN APP_NAME="$APP_NAME" node /kaw/brand.mjs /upstream /src/apps/web/dist

# For CI (--target check): the build strips types without looking at them.
FROM build AS check
COPY typecheck.mjs /kaw/
RUN node /kaw/typecheck.mjs

FROM nginxinc/nginx-unprivileged:1.29-alpine@sha256:0c79d56aee561a1d81c63f00eee5fb5fe29279560cdc55e91425133104c7fbe6
LABEL org.opencontainers.image.source=https://github.com/lhns/kube-agent-workspaces
# Upstream's licence and notices go with the image, beside what is served.
COPY --from=build /src/LICENSE /licenses/LICENSE
COPY --from=build /src/third-party-licenses /licenses/third-party-licenses
COPY --from=build /src/apps/web/dist /usr/share/nginx/html
# The one served file beside the line in About that names upstream (package/About.tsx). Copied
# after the check, which is about the app.
COPY --from=build /src/LICENSE /usr/share/nginx/html/upstream-license.txt
COPY nginx.conf /etc/nginx/conf.d/default.conf
