# 0021 API keys for tools outside

Status: Proposed (2026-12-23). Changes one point of [0017](0017-one-front-door-and-one-api.md): the model address for IDEs gets a host name of its own.

## Context

Users want the paid models ([0018](0018-litellm-for-paid-models.md)) in an IDE or script on their own computer. Such a tool can't sign in through Authelia; it only sends a key. On the UI's host name nothing may bypass the sign-in, because the gateway believes the user name the sign-in proxy sends. LiteLLM takes only whole keys, not hashes, and the gateway may hold neither its admin key nor rights on Secrets.

## Decision

- **A `ModelKey` resource** per key: user, label, models, budget and an expiry date (required, at most 90 days ahead). The gateway creates it for the signed-in user. The controller registers it for the same LiteLLM user as the workspaces, so the monthly limit covers everything.
- **The value is shown once and stored nowhere.** The gateway makes a random `sk-kaw-…`, answers with it and puts only its SHA-256 in the `ModelKey`. LiteLLM knows the key as `sk-<that hash>`.
- **A door of its own**, off by default: a Deployment with its own Service and host name, without Authelia. It hashes the key it gets and passes the result to LiteLLM. So the hash alone opens nothing there, and neither do workspace keys or the admin key. It has no Kubernetes access, knows no users and forwards only `GET /v1/models` and `POST /v1/chat/completions`, with the content type and no other header of the client.
- **The gateway answers only to its own host name**, so a wrong route can't expose it without sign-in.
- **Deleting works at once:** a finalizer holds the `ModelKey` until LiteLLM has deleted the key. The controller also deletes it at its expiry date.
- At most 10 keys per user. Claude and ChatGPT subscriptions are never offered.

## Consequences

- One address is reachable from outside without Authelia. Whoever has a key can spend its budget until it expires or is deleted. An installation can keep the host name inside a private network or VPN.
- Keys can be registered again after LiteLLM loses its database, without the user noticing.
- Whoever can read `ModelKey` objects and reach LiteLLM directly could use a key. Those are administrators only; the network policies keep others from LiteLLM.
