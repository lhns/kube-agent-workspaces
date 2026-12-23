# User API

Served by the gateway under `/.kaw/api/v1/`, JSON only. The caller is the signed-in user; no request names an owner. See [ADR 0017](adr/0017-one-front-door-and-one-api.md).

| Request | Meaning |
| --- | --- |
| `GET me` | `{"name", "csrf", "cost"?: {"spend", "budget"}}`; also sets the CSRF cookie |
| `GET options` | `{"profiles": [{"name", "storage"}], "grants": [{"name", "hosts"}]}`, never secret names |
| `GET workspaces` | `{"workspaces": [Workspace]}`, only the caller's |
| `POST workspaces` | creates one: `{"name", "repository"?: {"url", "ref"?}, "profile"?, "storage"?, "grants"?}`, answers 201 with the Workspace |
| `GET workspaces/{name}` | one Workspace |
| `PATCH workspaces/{name}` | `{"powerState"?, "storage"?, "grants"?}` |
| `DELETE workspaces/{name}` | 202 with `{"volume"}`, the volume that stays |

`Workspace`: `{"name", "repository", "profile", "storage", "grants", "powerState", "phase", "message", "serverID", "createdAt", "cost"?: {"spend", "budget"}}`.

- Changes need the header `X-Kaw-CSRF` with the value from `me`, the matching cookie, and a same-origin request.
- Errors are `{"error": {"code", "message"}}` with codes `invalid`, `not_found`, `conflict`, `forbidden`, `unavailable`. Another user's workspace is `not_found`; a name that is taken by anyone is `conflict`.
- Names are unique across users for now.
- `cost` is there with [LiteLLM](../charts/kube-agent-workspaces/README.md#model-costs), in dollars as strings. A workspace's is its spend and limit over its life; the one in `me` is the user's spend and limit this month, across all workspaces including deleted ones. Both are updated about once a minute. They can't be set here: a request with a `budget` is `invalid`.
- Later: API keys.
