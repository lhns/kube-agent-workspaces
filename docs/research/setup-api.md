# The setup between the platform and the sandbox

The contract of [ADR 0046](../adr/0046-my-setup-is-files-and-a-script.md) for whoever writes the
helper in the sandbox. Design: [my-files.md](my-files.md). The user API is in
[user-api.md](../user-api.md#my-setup).

## setup.json

`/etc/kaw/setup/setup.json`, in a read-only projected volume that is mounted whole.

```json
{"version": "9b1c0d…",
 "files": {".claude/CLAUDE.md": {"content": "…"},
           ".local/bin/today": {"content": "#!/bin/sh\n…", "executable": true},
           ".codex/AGENTS.md": {"link": ".claude/CLAUDE.md"}},
 "script": "mise install\n"}
```

- **A missing file means "not known yet", never "off".** The helper then does nothing. It can
  appear after the start, and a change replaces it.
- `files` is always there, and `{}` with the switch off or nothing in the setup. `script` is
  absent without one.
- An entry has `link`, or `content` (possibly `""`), and `executable` only when true. A `link`
  and every key are paths below the home without `~/`: relative, no `.`, `..` or empty segment,
  no control or invisible characters, not in `.paseo`, `.t3` or `.kaw`. No key is below another.
- `content` and `script` are UTF-8 text without NUL.
- `version` is 32 hex digits and stands for everything else in the file: the same setup has the
  same version. The pod's annotation `workspaces.lhns.github.io/setup` changes with it.
- At most 200 files and 900,000 bytes for the whole file.

## The image

An image that has `/etc/kaw/setup.js` is taken to follow the setup: the `ca-bundle` init
container writes the word `setup` to its termination log. The others get no requests, and their
sandboxes say that the image is too old.

## Port 3775

Beside the report of the projects, which stays at `GET /`. Bodies and answers are JSON. The
helper listens while the setup has files or a script, while its record still has anything, so that
a file that stayed can be removed, and for 90 seconds after, to say that the last change arrived.

| Request | Body | Meaning |
| --- | --- | --- |
| `GET /setup` | | the answer below |
| `POST /setup/run` | `{"version"}` | run the script of that version. `409` if `setup.json` has another one, or isn't there: nothing is done, and the gateway asks again for up to 10 s. Otherwise it stops a running one, begins and answers `200` with the answer below |
| `POST /setup/replace` | `{"path", "seen"}` | only for a path it reports as kept. `409` if what is there is no longer what `seen` names: nothing is done. Otherwise the old content goes to `~/.kaw/setup/replaced`, the path becomes what the setup says (with the switch off: it is removed), and the answer is `200` with the answer below |

Neither request is stored: after a restart nothing remembers it. Any other status counts as "no
answer", except `404` and `405`, which say that the image can't do it.

## The answer

```json
{"version": "9b1c0d…", "full": false,
 "kept": [{"path": ".claude/settings.json", "why": "changed", "seen": "3f9a…"}],
 "script": {"state": "failed", "since": "2027-01-01T12:00:00Z", "seconds": 4, "output": "…"}}
```

| Field | |
| --- | --- |
| `version` | required: that of the `setup.json` last applied; `""` before there was one. An answer without it is none |
| `full` | the disk had no room for something |
| `kept` | the paths that aren't as the setup says, each once, as keys in `setup.json` |
| `why` | `there` (the sandbox had it), `changed`, `deleted`, or `blocked` (a folder where the file should be, or a file where a folder is needed) |
| `seen` | up to 64 hex digits that name what is there now, `""` for nothing |
| `script` | the last run in this sandbox, absent without one |
| `state` | `running`, `done`, `failed`, `killed` or `interrupted` (the sandbox restarted while it ran) |
| `since` | when it began, RFC 3339 |
| `seconds` | how long it ran, or has run |
| `output` | the last 16 KB of what it wrote |

The gateway believes none of it. It reads at most 512 KB (a longer answer is none), drops
entries and states with words it doesn't know and paths that couldn't be in a setup, and cuts
`output` to its last 16 KB without escape sequences and other control characters.
