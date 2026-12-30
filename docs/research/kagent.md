# kagent and Agent Substrate: what they could replace

Read on 30 December 2026: kagent v1.1.1, Agent Substrate v1.1.0, their documents and source. Nothing was installed or tried. Replaces the older remark "not a fit: own runtime", from before kagent had Claude and Codex.

## In short

- **kagent as a whole:** no. It would remove nearly all our code, and with it both interfaces and most of the [spec](../spec.md).
- **kagent's sandboxes under our interfaces:** no. They are for short jobs.
- **Agent Substrate**, the runtime below kagent, in place of our pods and proxy: possible in principle, for at most 1,800 of about 52,000 lines. Not now; four questions come first.

## What they are

kagent runs agents that are described as Kubernetes resources and talked to by its own web page, a CLI, A2A and MCP. Claude Code and Codex are among its runtimes. Substrate runs them as "actors" in gVisor or microVMs, saves idle ones to object storage and brings them back on the next request, by its account in under half a second. It also controls outgoing traffic and puts credentials into requests outside the sandbox, as our proxy does.

## Our code by what it does

Lines without tests and generated files; patches counted as files, with their context.

| Part | Lines | With Substrate |
|---|---|---|
| Interfaces: Paseo patches, plugin, second interface | 21,900 | stays |
| Tests and tools | 12,300 | stays, partly rewritten |
| Models and accounts | 2,600 | stays |
| Sandbox image | 2,600 | stays |
| Chart | 2,400 | stays, partly rewritten |
| Front door, users, limits | 1,300 | stays |
| Projects | 1,300 | stays |
| Git accounts | 950 | mostly stays; its credential provider would be ours to write |
| Sandbox pod, disks, kept disks, room | 1,100 | about half goes; disks, restore and limits are written anew, as there are no volumes |
| Proxy and its certificates | 700 | goes, replaced by a translation into Substrate's rules |

New: a PostgreSQL for it, object storage, its node service, and the translation from a `Workspace` to its templates and rules.

## Option 1: kagent as a whole

| Spec | kagent 1.1.1 |
|---|---|
| Claude and ChatGPT subscriptions (A1, A2, A10) | API keys and Bedrock only. Open requests: [#3939](https://github.com/kagent-dev/kagent/issues/3939), [#3866](https://github.com/kagent-dev/kagent/issues/3866). Our LiteLLM might bridge it for Claude; not tried |
| OpenCode, Oh My Pi | not there; an adapter of one's own is possible |
| Paseo and T3 | not usable; it has its own page. No terminal, file view or diff was found in its source |
| Several projects in one sandbox (P2) | one repository per agent, prepared once at a fixed commit, without a fetch later |
| Git accounts, chosen per sandbox (A6) | a credential per rule, set by an administrator in Kubernetes |
| Users | sign-in through a proxy; sessions have an owner, but authorization is off by default and has to be supplied in code |
| Costs with limits per user and sandbox (C1) | tokens are reported for its own runtimes, not for Claude and Codex; no budget was found |

It would supersede ADR 0001 to 0004, 0013, 0017, 0019, 0031 and 0040.

## Option 2: kagent's standalone sandboxes

They end after an hour, at most a day by default, and use doesn't extend that. Saving ends their processes. They offer commands and files, not a server inside such as Paseo's. That is not a sandbox to come back to (ADR 0002).

## Option 3: Agent Substrate instead of our pods and proxy

To gain: quick starts, idle sandboxes that take no memory, changed access without a new proxy, and less security code of our own.

To answer first:

1. **Cluster.** It needs Kubernetes 1.36 with two features switched on that are off by default there, or 1.37, and Linux 6.7, or 6.6.23 and later.
2. **CPUs.** A saved memory image only comes back on a worker with the same CPU features ([#1657](https://github.com/agent-substrate/substrate/issues/1657), [#4765](https://github.com/agent-substrate/substrate/issues/4765)). Some of our nodes lack AVX2. Saving files only avoids this, but then every start is a cold one.
3. **Runtime.** It brings its own gVisor or Kata with Cloud Hypervisor. Codex needed a fix in gVisor here ([ADR 0006](../adr/0006-keep-gvisor.md)), and containers inside a sandbox need trying.
4. **Files and connections.** Files are saved as one archive to object storage; what 20 GB cost each time is unknown, and volumes are a preview. Paseo keeps a connection open, so it must be tried who puts a sandbox to sleep and when. Uploads to S3 stores other than Amazon's have an open bug ([#4707](https://github.com/agent-substrate/substrate/issues/4707)).

It is seven months old and moves fast: 1.0 and 1.1 are out.

## Plan

1. **Now:** change nothing. Finish what is planned.
2. **Two cheap answers:** the cluster's Kubernetes and kernel versions, and whether starting in about 45 seconds and idle memory bother the owner. If neither does, stop here.
3. **A trial, if so:** Substrate on a test cluster, one sandbox image as an actor. Pass: Paseo stays connected; Codex runs commands in parallel; a start is under 5 seconds on nodes with and without AVX2; 20 GB of files are saved without waiting; a changed Git server counts at once; `test/e1-isolation.sh` holds.
4. **Only if all pass:** `profiles.*.runtime: substrate` beside today's way, then move the sandboxes one by one.

Look again when kagent supports subscriptions, or when Substrate's volumes are no longer a preview.

Beside the platform, kagent can still be useful for something else: unattended agents that look after the cluster. That needs none of our code.
