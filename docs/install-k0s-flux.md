# Installing on the k0s cluster

Text for the agent that maintains k0s-flux. Its images are published and tested. If an older version is already installed, change it to these values.

---

Please install **kube-agent-workspaces** through Flux, in its own namespace `agent-workspaces`. It is a controller that turns one `Workspace` object into a gVisor sandbox with Paseo and coding agents, a volume, and a proxy that holds the secrets. Everything is public on ghcr.io: the Helm chart as an OCI artifact and the three images. Flux needs no deploy key and no pull secret.

**Why its own namespace:** the controller can read every Secret in its namespace and mount it into pods. Nothing else may live there. `agent-test` stays as it is.

**1. Source**

```yaml
apiVersion: source.toolkit.fluxcd.io/v1
kind: OCIRepository
metadata:
  name: kube-agent-workspaces
  namespace: agent-workspaces
spec:
  interval: 1h
  url: oci://ghcr.io/lhns/kube-agent-workspaces/charts/kube-agent-workspaces
  layerSelector:
    mediaType: application/vnd.cncf.helm.chart.content.v1.tar+gzip
    operation: copy
  ref:
    tag: 0.1.0-main.10
```

The HelmRelease refers to it with `chartRef`. The chart version brings the matching controller image.

**2. Cluster-wide**
- The chart contains two CRDs. Helm installs them once and never upgrades them, so use Flux's `crds: CreateReplace`.
- agent-sandbox, kube-vnet and the RuntimeClass `gvisor` exist already. Check that agent-sandbox serves `agents.x-k8s.io/v1beta1`. The controller needs no ClusterRole.

**3. Namespace `agent-workspaces`**
- Managed by kube-vnet, like `agent-test`.
- Pod Security: the same level as `agent-test`. The sandbox sets no seccomp profile, because Codex's own sandbox doesn't start under `RuntimeDefault`.
- ResourceQuota, enough for three workspaces and one user's home server: 12 pods, 6 PVCs, 30Gi on `ceph-rbd` and 0 on the other classes, requests 4 CPU and 12Gi, limits.memory 24Gi, no LoadBalancer or NodePort services. Kept volumes of deleted workspaces count too.
- LimitRange: container default memory limit 256Mi, default request 25m CPU and 64Mi. Quotas refuse pods without these.

**4. HelmRelease `agent-workspaces`, values**

```yaml
networkPolicy:
  dns:
    cidrs: [172.19.0.10/32]
config:
  home:
    image: ghcr.io/lhns/kube-agent-workspaces/paseo:0.22.2-34471dfa94531bf7282956c96dc618b1d44b5b19
    storageClassName: ceph-rbd
  profiles:
    default:
      image: ghcr.io/lhns/kube-agent-workspaces/workspace:28d344768334c5e7516dfd1c734b391807235150
      storageClassName: ceph-rbd
```

The gateway stays off for now. No workspace needs pinning to a node: the image runs without AVX2.

**5. Access for the test account** (ServiceAccount `tester` in `agent-test`), as a Role in `agent-workspaces`:

| resources | verbs |
| --- | --- |
| `workspaces` and `users` in the group `workspaces.lhns.github.io` | get, list, watch, create, patch, delete |
| pods, pods/log, services, configmaps, events, persistentvolumeclaims, resourcequotas, deployments, sandboxes, networkpolicies, virtualnetworks | get, list, watch |
| pods/exec | create, get |
| persistentvolumeclaims | delete |

No access to Secrets.

**6. Check and report**
- The controller pod is ready, and `kubectl get workspaces -n agent-workspaces` answers.
- Say what you had to do differently.

**Undo:** remove the HelmRelease, then the namespace. Deleting the CRDs deletes every `Workspace` and `User`.
