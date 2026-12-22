# kube-agent-workspaces

Installs the controller and, optionally, the gateway into one namespace. A `Workspace` becomes an
[agent-sandbox](https://github.com/kubernetes-sigs/agent-sandbox) `Sandbox` with its own volume and
its own [iron-proxy](https://github.com/ironsh/iron-proxy). Every workspace owner gets a `User` with
a home server: a session server that lists their workspaces
([ADR 0019](../../docs/adr/0019-a-user-resource-with-a-home-server.md)).

## Needs

- agent-sandbox (`agents.x-k8s.io/v1beta1`).
- [kube-vnet](https://github.com/lhns/kube-vnet), managing the namespace. Without it, nothing stops one
  sandbox from using another's proxy.
- A CNI that enforces NetworkPolicy.
- The runtime class of the profiles (`gvisor` by default).

```sh
helm install agent-workspaces charts/kube-agent-workspaces -n agent-workspaces
kubectl get workspaces -n agent-workspaces
```

Helm does not upgrade the files in `crds/`; apply them when upgrading.

## The gateway

The gateway is the front door: the [user API](../../docs/user-api.md) under `/.kaw/api/v1/`, and
everything else from the signed-in user's home server. It does not sign anyone in: a proxy such
as Authelia with forward auth does, and passes the name on in a header.

```yaml
gateway:
  enabled: true
  publicHost: agents.example.com
  trustedProxyCIDRs: [10.0.0.10/32]   # the sign-in proxy, nothing else
  requiredGroup: agents
config:
  home:
    image: registry.example.com/paseo-patched:0.22.2
```

The administrator provides:

- A Paseo image built with [`patches/paseo`](../../patches/paseo) applied, as `config.home.image`.
  Without the patch a sandbox can run code in the user's browser and so use the user API.
- A route (Ingress or HTTPRoute, not part of this chart) to the Service `<release>-gateway`, port
  8080, with TLS, sign-in and WebSockets. It must pass on `Host` and `X-Forwarded-Proto`, and
  **replace** the identity headers, never append to what the client sent.
- With kube-vnet, a way in: `gateway.podLabels` or a `VirtualNetworkBinding` that lets the
  proxy's pods reach the gateway's.

Anyone who can connect from a trusted address can be any user. Never list a range that holds
sandboxes or home servers.

Not there yet: any signed-in user can ask for any grant and profile, and for any number and size
of workspaces. Limit the total with a `ResourceQuota`.

## Behaviour worth knowing

- The volume `<name>-home` is never deleted, also not by uninstalling. A new workspace of the same
  name is refused until the volume is removed by hand.
- A changed grant restarts the proxy. A grant that adds a variable, and a changed profile, reach the
  sandbox at its next start; the status says so for variables.
- A changed value inside a grant's Secret needs a restart of `deployment/<name>-proxy`.
- Who may write a `Workspace` chooses its owner and grants: leave that to administrators. Users
  go through the gateway.
- A home server and its small volume exist per workspace owner, also without the gateway.
  Deleting a `User` removes them; it comes back while the user has workspaces.
- `sessionsNetwork` is gone from the values: each user has a network `home-<user>` instead.
  Remove it from your values. A running workspace joins the new network at its next start, so
  stop and start workspaces made before.
- Workspace names must not start with `home-`.
