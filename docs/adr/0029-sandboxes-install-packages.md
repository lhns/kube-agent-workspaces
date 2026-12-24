# 0029 Sandboxes install packages from public registries

Status: Proposed

## Context

Only Node projects could install anything: the proxy let through GitHub and npm, and the image had no other tools. The sandbox has no root.

## Decision

The default profile allows the download hosts of the common package managers, each by name. The image carries Python, a C compiler and mise, which installs other languages into the home volume. Only `storage.googleapis.com`, where anyone may have a bucket, is limited to reads of the Go module proxy's folder.

## Consequences

- Agents run code from public registries, inside the same boundary as before.
- **A sandbox can send data to any server, without an account.** `proxy.golang.org` and `sum.golang.org` fetch a module they don't know from the address in its name, so whatever is in the requested path reaches that server. The host list does not stop this. Both stay in the defaults, because Go works badly without them. An installation that must not leak this way sets an `allowedHosts` without the two; Go then needs `GOPROXY=direct` and `GOSUMDB=off`, and gets only modules from allowed hosts.
- The proxy checks hosts, not methods: a sandbox can also send data to these services, such as by publishing a package with a token of its own. An installation that cannot accept that sets its own `allowedHosts`.
- mise is a new dependency, pinned by checksum. It trusts the registries' and GitHub's builds.
- Java ignores the usual proxy and CA variables: the entrypoint sets `JAVA_TOOL_OPTIONS` and writes a truststore.
