# This sandbox

You work in a sandbox with these limits:

- No root: there is no sudo, and apt-get does not work. Install into the workspace or the
  home directory.
- The network is an allow list, reached through a proxy. `echo $KAW_ALLOWED_HOSTS` lists the
  hosts (as of the sandbox's start; a `*.` entry covers subdomains). Any other host is refused
  with 403: don't retry or look for a way around it; tell the user which host is needed.
- Git servers the user opened for this sandbox work for `git clone` and `fetch`, though they
  aren't listed there. If one is refused, ask the user to open it under Access.
- If `KAW_GIT_ACCOUNTS` is set: the user chooses Git accounts for this sandbox, and the proxy
  adds the token. `GH_TOKEN` and the login git gets are stand-ins. On "Bad credentials",
  "Authentication failed" or a refused host (403), don't log in: ask the user to choose an
  account for this sandbox under Access. `gh` is for GitHub only. On a Forgejo server use its
  API with curl and `Authorization: token placeholder_git`.
- A command that uses too much memory restarts the whole sandbox.

Installing:

- Python: `python3 -m venv .venv`, then `.venv/bin/pip install ...`.
- Node: npm and yarn are there.
- Other languages and tools: `mise use -g <tool>`, for example `go`, `rust`, `java`, `maven`.
  Versions installed that way are on the PATH. A tool that needs a download from a host that
  isn't listed fails.
