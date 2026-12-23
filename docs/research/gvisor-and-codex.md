# gVisor and Codex

Codex's command sandbox failed inside gVisor. The cause was a gVisor bug that is fixed in the release the cluster runs. A second bug affects commands started in parallel. Both were later run on the cluster ([test results](../test-results.md#test-a-harnesses-in-gvisor)). The second is still open upstream; the cluster runs gVisor with the fix (option 3 below).

## Background

Codex runs commands through [bubblewrap](https://github.com/containers/bubblewrap), which it bundles, plus a seccomp filter. When a command must not reach the network, bubblewrap creates a new network namespace and sets up its loopback interface.

## Bug 1: loopback already configured (fixed)

[openai/codex#51555](https://github.com/openai/codex/issues/51555) reports this with Codex 0.160.1 on `runsc release-20260928.0`:

```text
bwrap: loopback: Failed RTM_NEWADDR: No child process
```

1. bubblewrap asks the kernel to add `127.0.0.1/8` to `lo`, with the flag `NLM_F_EXCL`: fail if the address exists ([S], `network.c`).
2. Linux creates `lo` in a new network namespace down and without addresses.
3. gVisor created it with `127.0.0.1/8` and `::1/128` already assigned, so the request failed with "already exists" ([S]).

The "No child process" text is misleading. bubblewrap's reply reader returns -1 without setting `errno`, so the message shows a leftover value.

**Fix:** gVisor commit `80f80e7ae5`, "netstack: fix bubblewrap", merged on 2026-11-05. A new `lo` now starts down and empty.

| Build | Contains the fix |
| --- | --- |
| cluster, `release-20261207.4` | yes ([S]) |
| local `gvisor-windows` fork, HEAD | yes ([S]) |

## Bug 2: parallel starts collide (open)

[gvisor#17813](https://github.com/gvisor/gvisor/issues/17813), fix proposed in [PR 17815](https://github.com/gvisor/gvisor/pull/17815).

1. bubblewrap binds its netlink socket to its own process ID. In a new PID namespace that is always 1.
2. Linux keeps netlink port IDs per network namespace. gVisor keeps one set for the whole sandbox ([S], `Kernel.NetlinkPorts`).
3. When two bubblewrap processes overlap, the second silently gets another ID. bubblewrap rejects the reply because the ID isn't its own, and exits with the same `RTM_NEWADDR` message.

Reported failures ([C]):

| Case | Without the patch | With the patch |
| --- | --- | --- |
| 100 starts, one at a time | 0 | not reported |
| 200 starts, 8 at a time | 21 and 29 | not reported |
| 16 at once | 1, 5, 3 | 0 |
| 32 at once | 10, 8 | 0 |
| 64 at once | 19, 20, 20 | 0 |

The last three rows come from someone who hit this with Codex's sandbox in production. That also suggests Codex's sandbox otherwise works in gVisor.

### The patch

The PR moves the port allocator from the kernel object to the network namespace: 47 lines added, 13 removed, with a syscall test. On 2026-12-22 it was open, mergeable and waiting for review.

Options:

1. **Test first.** Normal use starts few commands at once, so it may rarely matter.
2. **Help get the PR merged.** Another user has offered to take it over.
3. **Run a patched `runsc`.** Apply the PR to the pinned release, build it, and change the URL and sha256 in `k0sctl.yaml`. Every bump drains every worker (k0s-flux, `infra/gvisor/README.md`).
4. **Retry** failed bubblewrap starts through a wrapper. One user in the PR does this.

The local fork is a Windows port based on the `go` branch, so a small Linux build from the pinned release tag is the better base for the cluster.

## Landlock

OpenShell needs Landlock ABI 3.

| gVisor release | Landlock |
| --- | --- |
| `release-20261214.0` | ABI 1, behind a test-only flag, off |
| `release-20261221.0` and master | ABI 3, behind a test-only flag, off |

The flag's own help text says some file operations fail while it's enabled. Codex doesn't need Landlock, because it uses bubblewrap by default. Whether gVisor supports OpenShell's other requirement, seccomp user notification, wasn't checked.
