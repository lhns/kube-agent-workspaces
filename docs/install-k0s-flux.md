# Installing on the k0s cluster

Text for the agent that maintains k0s-flux. The commit in it is one whose two images were published.

---

Please install **kube-agent-workspaces** through Flux, in its own namespace `agent-workspaces`. It is a controller that turns one `Workspace` object into a gVisor sandbox with Paseo and coding agents, a volume, and a proxy that holds the secrets. Source: the private repo `lhns/kube-agent-workspaces`, chart `charts/kube-agent-workspaces`, commit `31981e09850f7b5fccda272ce57dfdae2cb82f73`. A local checkout is in `~/Documents/git/agent-workflow`; please only read it.

**Why its own namespace:** the controller can read every Secret in its namespace and mount it into pods. Nothing else may live there. `agent-test` stays as it is.

**1. Read access (ask the owner to create both, nobody else can)**
- a read-only deploy key on the repo, for a Flux `GitRepository`;
- a classic GitHub token with only `read:packages`, as pull secret `ghcr-pull` (type `kubernetes.io/dockerconfigjson`) in `agent-workspaces`.

Store both the way k0s-flux stores secrets.

**2. Cluster-wide**
- The CRD `charts/kube-agent-workspaces/crds/`. Helm installs it once and never upgrades it, so use Flux's `crds: CreateReplace`.
- agent-sandbox, kube-vnet and the RuntimeClass `gvisor` exist already. Check that agent-sandbox serves `agents.x-k8s.io/v1beta1`. The controller needs no ClusterRole.

**3. Namespace `agent-workspaces`**
- Managed by kube-vnet, like `agent-test`.
- Pod Security: the same level as `agent-test`. The sandbox sets no seccomp profile, because Codex's own sandbox doesn't start under `RuntimeDefault`.
- ResourceQuota, enough for three workspaces: 12 pods, 6 PVCs, 30Gi on `ceph-rbd` and 0 on the other classes, requests 4 CPU and 12Gi, limits.memory 24Gi, no LoadBalancer or NodePort services. Kept volumes of deleted workspaces count too.
- LimitRange: container default memory limit 256Mi, default request 25m CPU and 64Mi. Quotas refuse pods without these.

**4. HelmRelease `agent-workspaces`, values**

```yaml
image:
  tag: "31981e09850f7b5fccda272ce57dfdae2cb82f73"
imagePullSecrets: [{name: ghcr-pull}]
networkPolicy:
  dns:
    cidrs: [172.19.0.10/32]
config:
  imagePullSecrets: [{name: ghcr-pull}]
  profiles:
    default:
      image: ghcr.io/lhns/kube-agent-workspaces/workspace:31981e09850f7b5fccda272ce57dfdae2cb82f73
      storageClassName: ceph-rbd
```

**5. Access for the test account** (ServiceAccount `tester` in `agent-test`), as a Role in `agent-workspaces`:

| resources | verbs |
| --- | --- |
| `workspaces.workspaces.lhns.github.io` | get, list, watch, create, patch, delete |
| pods, pods/log, services, configmaps, events, persistentvolumeclaims, resourcequotas, deployments, sandboxes, networkpolicies, virtualnetworks | get, list, watch |
| pods/exec | create, get |
| persistentvolumeclaims | delete |

No access to Secrets.

**6. Check and report**
- The controller pod is ready, and `kubectl get workspaces -n agent-workspaces` answers.
- All workers' CPUs support AVX2 (`grep -c avx2 /proc/cpuinfo`). OpenCode in the image needs it.
- Say what you had to do differently. One worker had a taint on 22 December and took no pods; is that intended?

**Undo:** remove the HelmRelease, then the namespace. Deleting the CRD deletes every `Workspace`.
