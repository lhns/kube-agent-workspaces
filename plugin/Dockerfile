# Our plugin on top of a Paseo image, for the home servers. Paseo compiles the sources itself.
# Root-owned and outside the volume, so what a user can do in a home server doesn't change it.
ARG BASE
FROM ${BASE}
COPY paseo-plugin.json index.client.tsx index.server.ts /opt/kaw/plugin/
COPY client /opt/kaw/plugin/client
COPY server /opt/kaw/plugin/server
COPY shared /opt/kaw/plugin/shared
