# kube-agent-workspaces

Installs the `Workspace` controller into one namespace. A workspace becomes an
[agent-sandbox](https://github.com/kubernetes-sigs/agent-sandbox) `Sandbox` with its own volume and
its own [iron-proxy](https://github.com/ironsh/iron-proxy).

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

## Behaviour worth knowing

- The volume `<name>-home` is never deleted, also not by uninstalling. A new workspace of the same
  name is refused until the volume is removed by hand.
- A changed grant restarts the proxy. A grant that adds a variable, and a changed profile, reach the
  sandbox at its next start; the status says so for variables.
- A changed value inside a grant's Secret needs a restart of `deployment/<name>-proxy`.
- Who may write a `Workspace` chooses its owner and grants: leave that to administrators until
  there is a gateway.
