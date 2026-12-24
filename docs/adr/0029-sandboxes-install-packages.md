# 0029 Sandboxes install packages from public registries

Status: Proposed

## Context

Only Node projects could install anything: the proxy let through GitHub and npm, and the image had no other tools. The sandbox has no root.

## Decision

The default profile allows the download hosts of the common package managers, each by name. The image carries Python, a C compiler and mise, which installs other languages into the home volume. Only `storage.googleapis.com`, where anyone may have a bucket, is limited to reads of the Go module proxy's folder.

## Consequences

- Agents run code from public registries, inside the same boundary as before.
- The proxy checks hosts, not methods: a sandbox can also send data to these services, such as by publishing a package with a token of its own. An installation that cannot accept that sets its own `allowedHosts`.
- mise is a new dependency, pinned by checksum. It trusts the registries' and GitHub's builds.
- Java ignores the usual proxy and CA variables: the entrypoint sets `JAVA_TOOL_OPTIONS` and writes a truststore.
