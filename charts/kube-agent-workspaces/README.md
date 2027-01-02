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

The default profile runs plain Paseo without the harnesses; set `config.profiles.default.image` to
`ghcr.io/lhns/kube-agent-workspaces/workspace:<commit>`.

```sh
helm install agent-workspaces oci://ghcr.io/lhns/kube-agent-workspaces/charts/kube-agent-workspaces --version <version> -n agent-workspaces
kubectl get workspaces -n agent-workspaces
```

From a checkout, set `image.tag` to a published commit.

Helm does not upgrade the files in `crds/`; apply them when upgrading. The controller doesn't
start without all of them. With an older `User` CRD the day the files of a deleted sandbox are removed is not shown;
it is deleted all the same.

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
    image: ghcr.io/lhns/kube-agent-workspaces/paseo:0.22.4-<commit>
```

### The Sandboxes plugin

Users manage their sandboxes (the `Workspace` resources) and see model costs in Paseo, under
**Sandboxes** in the sidebar.
The [plugin](../../plugin) is built into our Paseo image and calls the user API from the browser.
The controller lists it in every home server's `config.json` before Paseo starts, and keeps the
user's other settings. With another image nothing changes.

Our Paseo build doesn't ask before it runs this plugin from the home server that served the page;
it does for every other plugin, and never runs a sandbox's. Stock Paseo asks each user to allow it
once per browser and home server, not again for new versions. Either way a user can block or allow
it under Settings → Plugins.

Work happens only in sandboxes: our Paseo build doesn't offer the home server for projects, agents
or terminals, and the plugin refuses them there
([ADR 0023](../../docs/adr/0023-the-home-server-holds-no-work.md)). Paseo's "Add project" asks which
sandbox, a new one included, and a sandbox holds any number of projects; after its last one is
removed the user is asked whether it goes too
([ADR 0033](../../docs/adr/0033-a-sandbox-holds-any-number-of-projects.md),
[ADR 0034](../../docs/adr/0034-the-home-server-adds-projects.md)).

### What you provide

- [Our fork of Paseo](https://github.com/lhns/paseo) with [`patches/paseo`](../../patches/paseo) applied, as `config.home.image`:
  `ghcr.io/lhns/kube-agent-workspaces/paseo:0.22.4-<commit>`.
  Without the patch a sandbox can run code in the user's browser and so use the user API.
- A route (Ingress or HTTPRoute, not part of this chart) to the Service `<release>-gateway`, port
  8080, with TLS, sign-in and WebSockets. It must pass on `Host` and `X-Forwarded-Proto`, and
  **replace** the identity headers, never append to what the client sent.
  It must not strip or override `Content-Security-Policy` or `Referrer-Policy`: the gateway sets
  them so that what sandboxes show can't send data elsewhere from the user's browser
  ([ADR 0025](../../docs/adr/0025-a-content-security-policy-at-the-gateway.md)). HTML previews are
  static because of it, and outside images don't load.
- With kube-vnet, a way in: `gateway.podLabels` or a `VirtualNetworkBinding` that lets the
  proxy's pods reach the gateway's.

Anyone who can connect from a trusted address can be any user. Never list a range that holds
sandboxes or home servers.

### Limits

By default any signed-in user can ask for every grant and profile, and for any number and size of
sandboxes. All of these are optional:

```yaml
config:
  userLimits:
    sandboxes: 5      # at once, per user
    storage: 200Gi    # per user: the volumes of their sandboxes and of deleted ones
  profiles:
    big:
      image: ...
      groups: [agents-admins]   # only members of one of them
  grants:
    - name: deepseek
      hosts: [api.deepseek.com]
      groups: [agents-paid]
```

- The gateway enforces them; who writes `Workspace` objects directly is not limited.
- Groups come from the same header as `requiredGroup`. A profile or grant without `groups` is for
  everyone.
- Running sandboxes stay when a limit or a group changes.
- With `userLimits` the gateway must have one replica, and is stopped before its successor starts.
- The storage limit is soft by a moment: a disk counts once the controller has listed it. Limit
  the total with a `ResourceQuota`.

## A second interface

Beside Paseo, over the same sandboxes: an interface built from the source of T3 Code, under a name
of its own ([ADR 0040](../../docs/adr/0040-a-second-frontend-beside-paseo.md)). Off by default; with
it off no user sees a difference. Accounts are added in Paseo and count in both. Chats are each
interface's own.

```yaml
secondUI:
  enabled: true
  host: agents-app.example.com      # its web app
  boxesHost: boxes.example.com      # its sandboxes
  web:
    image: ...                      # built from second-ui/web
config:
  profiles:
    default:
      image: ghcr.io/lhns/kube-agent-workspaces/workspace:<commit>
      secondUIImage: ...            # built from second-ui/box on that workspace image
```

The images are `ghcr.io/lhns/kube-agent-workspaces/second-ui:<commit>` and
`…/workspace-second-ui:<commit>`, the second built on the workspace image of the same state.

What you set up before it:

1. Two DNS names with certificates, leading to the gateway's Service like `gateway.publicHost`,
   with the same rules for the route: `Host` passed on, identity headers replaced, WebSockets.
   **No CORS, framing or policy headers of the reverse proxy's own** on either.
2. The sign-in proxy's session cookie for the domain above all three names (Authelia:
   `session.cookies[].domain`), and the same access rule for them.
3. One more rule, before that one, because a browser never sends cookies with a preflight and
   Authelia would answer it with a redirect, which browsers refuse. The gateway answers it with
   constants and forwards none:

```yaml
access_control:
  rules:
    - domain: boxes.example.com
      methods: [OPTIONS]
      policy: bypass
    - domain: [agents.example.com, agents-app.example.com, boxes.example.com]
      policy: one_factor
```

Without that rule the app opens, lists the sandboxes and connects to none of them.

- A sandbox gets the second interface at its next start, if its profile names an image for it. It
  needs 0.3 to 0.7 GB more: the pod requests 512Mi more. With a memory limit below 4Gi, one of
  the two interfaces may run out of it, which ends the sandbox.
- The server's database in a sandbox only moves forward: after an update of the image, the older
  one can't read it.
- With kube-vnet the chart makes the network `second-ui` (gateway to the web app). `boxes` (gateway
  to sandboxes, port 3773) is always there: the gateway also asks sandboxes how far the projects
  are that were asked for (port 3775, [ADR 0041](../../docs/adr/0041-projects-are-a-job-of-the-platform.md)).
- A sandbox is taken as hostile: only listed paths and headers pass the gateway, both ways. Pages
  that agents draw are static, as in Paseo.
- In OpenCode, the default mode asks you before each command and edit.

## Private repositories

A user adds a Git account once and chooses it for each sandbox that needs one
([ADR 0035](../../docs/adr/0035-git-servers-and-accounts-per-sandbox.md),
[user API](../../docs/user-api.md#git-accounts)). The sandbox's proxy adds the token to git's and
the API's requests; agents only see stand-ins. git and `gh` can then clone, push and open pull
requests.

- Accounts need `accounts.enabled` (see [Accounts](#accounts)), and the workspace image of the
  same release. GitHub's sign-in also needs `accounts.signIn.image`; without it users paste a
  token. Nothing has to be set up at GitHub: it shows the app as "GitHub CLI".
- **Upgrading**: apply the CRDs (`kubectl apply -f crds/`), which Helm doesn't do. No account is
  chosen for any existing sandbox: each user adds theirs and chooses it under Access, and until
  then private repositories don't work in a restarted sandbox. A sandbox that was running needs
  one stop and start to use an account. A login made inside a sandbox is removed at its next
  start (and ended at GitHub if it can be reached); a stopped sandbox and a deleted one that is still kept hold theirs
  until then. To end them all at once, remove "GitHub CLI" at GitHub first.
- **git LFS doesn't work on private repositories**: servers repeat the login in its answers, so
  the token never goes there. A grant that replaces a token for a Forgejo or Gitea host has that
  hole today if its clients send Basic logins.
- An agent in a sandbox with an account can do all the account can: read and change every
  repository it reaches, and leave access behind, such as a deploy key. A fine-grained token
  gives less.
- Without accounts (`accounts.enabled: false`), `gh auth login` in a sandbox's terminal still
  works, and keeps the login in the sandbox.
- It needs `github.com` and `api.github.com` in the profile's `allowedHosts`, or the account opens
  only git's paths there and the API.

## Git servers

A user types a repository's address in New project, and the sandbox may then clone and fetch from
that server ([ADR 0035](../../docs/adr/0035-git-servers-and-accounts-per-sandbox.md)). Nothing has
to be set for public servers. Private networks stay closed: the proxies and the controller refuse
private, loopback and link-local addresses, whatever a name leads to.

Sandboxes connect over https only. The app takes an address in SSH form (`git@HOST:PATH`,
`ssh://…`, `git://…`) as the https one, and git in a sandbox does the same for GitHub and for the
servers opened or chosen for it, so that submodules named that way are fetched. Without accounts
(`accounts.enabled: false`) git does it for GitHub alone.

A server on a private network, or with a CA of its own, has to be listed. The entry opens nothing by
itself, and works without `accounts.enabled`:

```yaml
accounts:
  gitServers:
    - url: https://git.example.org       # https, host and optional port, no path
      # Where the name leads if that is a private address, or if the port isn't 443: exactly
      # these addresses are allowed, on that port only.
      addresses: [192.168.1.20]
      # If the certificate isn't from a public CA: the CA in PEM.
      ca: |
        -----BEGIN CERTIFICATE-----
        ...
```

- A public name that your network's DNS answers with a private address counts as private and needs
  an entry. The page says so when the address is typed (with accounts enabled), or when copying
  fails.
- A proxy whose sandbox has a server with a `ca` open trusts that CA for every host.
- **A server in the same cluster.** If the name leads to a Service or an ingress, a policy by
  address may not match, since many clusters check the pod's address after translation. Then add a
  policy of your own, as policies add up:

  ```yaml
  apiVersion: networking.k8s.io/v1
  kind: NetworkPolicy
  metadata: {name: proxies-to-forgejo}   # in the chart's namespace
  spec:
    podSelector: {matchLabels: {workspaces.lhns.github.io/role: proxy}}
    policyTypes: [Egress]
    egress:
      - to: [{namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: forgejo}}}]
        ports: [{protocol: TCP, port: 3000}]   # the pod's port
  ```
- The guards take for granted that the cluster's pods and Services have private addresses.
- An agent can send data to every server a user opened for its sandbox, hidden in the addresses it
  reads there.
- The controller only answers the New project sheet's check of an address where `accounts.enabled`
  is on.

## What agents can do in a sandbox

With our workspace image and the chart's default profile
([ADR 0029](../../docs/adr/0029-sandboxes-install-packages.md)):

- **Install packages** without root. The image has Node with npm and yarn, Python with venv and
  pip, a C compiler, `jq`, `unzip` and [mise](https://mise.jdx.dev), which installs Go, Rust,
  Java, Maven, Gradle, Ruby, uv and more into the home volume. `allowedHosts` holds what those
  fetch from, by group; a tool mise gets from elsewhere is refused by the proxy. These were tried
  through the proxy: pip, npm, yarn (also 4, through corepack), Go modules, cargo, Maven, Gradle,
  gems and uv. What a user installs comes first on the PATH, except before the harnesses, `gh`
  and `mise`.
- **Know the limits.** Every harness reads a note about them, from a system-wide place
  (`image/agent-notes.md`); the user's own instruction files are left alone. The hosts are in
  `KAW_ALLOWED_HOSTS`, as they were at the sandbox's start.
- **Commit** as `Sandbox agent <agent@sandbox.invalid>` until `git config --global`, or the Git
  account chosen for the server, says otherwise.
- **Continue after a restart.** Paseo resumes the agents that were working
  (`agents.resumeOnStartup` in its `config.json`, on unless the user says otherwise), with a
  prompt that tells them to check before repeating anything. After the third crash within an
  hour they stay stopped.

Codex runs commands in a sandbox of its own, with the network on (`~/.codex/config.toml`
overrides it). That sandbox lets it write to the working folder and `/tmp` only, so an
install that writes to the home directory asks the user first.

The status of a sandbox says when it ran out of memory (for an hour after the restart) and when
the cluster has no room for it.

### Upgrading an installation

- **Own `allowedHosts`**: Helm replaces lists, so none of the new hosts arrive. Take what you want
  from the chart's [`values.yaml`](values.yaml), and use the new workspace image.
- **Own `storage`** of a profile stays. The default is now 20Gi (was 5Gi). Existing volumes keep
  their size: the controller writes it into the `spec.storage` of a `Workspace` without one, so it
  is shown, counted and grown from there. A tool that replaces the whole object (`kubectl
  replace`, rather than apply) must then name the size too, or the API server refuses it.
- The proxies of running sandboxes restart with the upgrade, so the new allowed hosts apply at
  once (open connections break). The new image and variables reach a sandbox at its next start.
- The image grows by about 540 MB.

## My setup

Users keep files for the home folder of their sandboxes, and a script, in the settings
([ADR 0046](../../docs/adr/0046-my-setup-is-files-and-a-script.md),
[user API](../../docs/user-api.md#my-setup)). It needs the gateway and no values.

- **Upgrading**: apply the CRDs first (`kubectl apply -f crds/`), which Helm doesn't do. `Setup`
  is new, and the controller doesn't start without it; `Workspace` and `User` have new fields, and
  with old ones of these nothing of a setup is saved. No sandbox from before uses it: its user
  switches it on. A running one gets it at its next stop and start, and needs a workspace image
  that follows it; the sandbox says so where either is missing.
- The controller shows a sandbox its owner's setup as the ConfigMap `<sandbox>-setup`, also with
  the switch off, when it is empty. A setup is at most 900 KB, once per user and once per sandbox
  that uses it in the cluster's store. A quota on ConfigMaps counts one more per sandbox.
- A `Setup` has its user's name and goes with the `User`. Back them up like the users' disks: it
  is what they typed.

## Model costs

Optional: LiteLLM counts what each workspace and user spend on paid models and stops at a limit
([ADR 0018](../../docs/adr/0018-litellm-for-paid-models.md)). The chart brings LiteLLM and a
Postgres. A sign-in inside a sandbox never goes through them.

First make a Secret in the namespace (the chart never makes one):

```sh
kubectl -n agent-workspaces create secret generic litellm \
  --from-literal=masterKey="sk-$(openssl rand -hex 24)" \
  --from-literal=saltKey="sk-$(openssl rand -hex 24)" \
  --from-literal=postgresPassword="$(openssl rand -hex 24)"
```

`saltKey` must never change. `postgresPassword` takes letters and digits only, and changing it
later needs the change in the database too.

```yaml
litellm:
  enabled: true
  existingSecret: litellm
  workspaceBudget: "20"   # dollars over a workspace's life
  userBudget: "100"       # dollars a month, across the user's workspaces
  models:
    - name: deepseek
      model: deepseek/deepseek-v4-pro
      apiBase: https://api.deepseek.com/v1
      apiKey: {name: deepseek, key: api-key}
```

- `spec.budget` of a `Workspace` (`kaw create --budget`) and of a `User` replace the defaults.
  Only who may write these objects can set them; the user API can't.
- Every workspace gets a key. A workspace that already runs gets the variables at its next
  start. In it, OpenCode and omp have a provider "LiteLLM" with these models.
- A model with `harnesses: [claude, codex]` is also offered as "Claude · Provided: <vendor or name>" and
  "Codex · Provided: …", entries of their own beside the user's, whose sign-in they don't use. Web
  search is off in them, and so is Claude Code's auto mode from February 16, 2027
  ([ADR 0037](../../docs/adr/0037-anthropic-accounts-get-all-of-claude-code.md)). Try a model there before naming it: these harnesses are made for their
  vendors' models. LiteLLM translates, and drops what the model doesn't support, such as the
  effort setting. Set `contextWindow` to the model's, or 128,000 is assumed.
- `kaw list` and `status.cost` show spend and limit, about a minute late. The condition
  `ModelsReady` says why a key isn't there.
- A limit is soft: a running call holds the price of `maxOutputTokens`, so calls are refused
  shortly before it, and a crash of LiteLLM or its database loses some counts. Use limits of
  several dollars. A user's month is LiteLLM's: it starts over on the 1st.
- LiteLLM reaches Postgres and the public internet only. A model server inside the cluster or a
  private network needs a `NetworkPolicy` of your own that lets LiteLLM's pods out to it.
- LiteLLM takes a few minutes to start. Workspaces don't wait for it.
- The Postgres volume `<release>-litellm-db` is kept on uninstall.
- Its `/public/*` routes, which name the configured upstream models, answer without a key.

For a `ResourceQuota`, on top of the workspaces: two pods (three while LiteLLM is updated),
memory requests of 1.15 GiB and limits of 2.5 GiB (2 GiB more during an update), CPU requests
of 150m, one volume of `litellm.postgres.storage` (2 GiB), two Services and one Secret per
workspace.

## Accounts

This switch is also for [Git accounts](#private-repositories). Optional, with LiteLLM: users store subscriptions and API keys once, and all their sandboxes use
them without seeing the secret ([ADR 0031](../../docs/adr/0031-accounts-belong-to-users-litellm-uses-them.md),
[user API](../../docs/user-api.md#accounts)). Providers: Claude (a sign-in, see below, or a pasted `claude setup-token`),
Anthropic, OpenAI, DeepSeek and OpenRouter.

1. Add a token to LiteLLM's Secret, with which the gateway hands the controller new secrets:

   ```sh
   kubectl -n agent-workspaces patch secret litellm -p \
     "{\"stringData\":{\"accountsToken\":\"$(openssl rand -hex 24)\"}}"
   ```

   Or put it in a Secret of its own, under the same key `accountsToken`, and name that in
   `accounts.existingSecret`: with encrypted Secrets in Git, such as SOPS, a new Secret can be
   made without the private key, which adding a key to an existing file needs.

2. When upgrading, apply the new CRD, which Helm doesn't do:
   `kubectl apply -f crds/workspaces.lhns.github.io_accounts.yaml`.
   With the old one no account is offered in omp.
3. Set `accounts.enabled: true`. LiteLLM restarts once.
4. Optional: set `accounts.signIn.image` to a workspace image of the same release. Users then
   sign in to a Claude subscription in a dialog and copy a code from claude.ai, instead of
   running `claude setup-token` on their own computer, and to GitHub with a code.

- Running sandboxes follow added, changed and removed accounts within seconds
  ([ADR 0038](../../docs/adr/0038-running-sandboxes-follow-the-accounts.md)). One that was
  started before the upgrade, or from an older image, needs a restart, and the accounts page
  says so.
- The sign-in service is one pod, `<release>-sign-in`, with the vendor's command and the
  `accountsToken` ([ADR 0032](../../docs/adr/0032-a-sign-in-service-makes-account-tokens.md)).
  Only the gateway may reach it; it reaches DNS, the controller's intake and the public
  internet on port 443, so it needs no proxy of yours. It holds sign-ins in memory: a restart
  ends those under way, and stored tokens stay. With kube-vnet it joins `accounts` and a
  network `sign-in`. Its requests count towards a `ResourceQuota`: one pod, 64 MiB of memory,
  a limit of 1 GiB and 50m of CPU. If `claude`'s output changes, new sign-ins fail and
  pasting stays.
- The workspace image must be of the same release, or a sandbox offers nothing new.
- A secret is in a Secret of its own. The controller, LiteLLM (encrypted with `saltKey`) and
  whoever reads Secrets in the namespace can use it. From the gateway to the controller it
  travels unencrypted inside the cluster; network rules let only the gateway connect. With
  `networkPolicy.enabled: false` only the token guards that port.
- With kube-vnet the controller joins a network for incoming connections, `accounts`. If you
  scrape its metrics, check that they are still reachable.
- If LiteLLM's database is lost, the controller registers every account again. Costs are lost.
- Claude Code with a Claude subscription or an Anthropic key can search the web at Anthropic. A
  search with a key costs $10 per 1,000 and is counted with its models' costs; models without a
  known search price, such as Haiku 4.5, can't search with a key. The administrator's models
  can't either.
- A user's own accounts are counted on a second LiteLLM user, `<user>.own`, without a budget.
- A provider's error that quotes a prompt is stored in LiteLLM's database and log.
- Administrators' models must not have names starting with `u/`, or holding `*`.
- The terms of a subscription may not allow this use; that is between the user and the vendor.

## Behaviour worth knowing

- A sandbox made through the gateway is the `Workspace` `<name>-<six hex digits of the owner>`, where `<name>` is what its user
  calls it ([ADR 0026](../../docs/adr/0026-names-per-user.md)). Below, and for `kubectl` and `kaw`, `<name>` is the object's.
- The volume `<name>-home` stays when its workspace is deleted, also after uninstalling. A new
  workspace of the same name is refused until it is gone, unless it restores it
  ([user API](../../docs/user-api.md), or `spec.restoreVolumeUID`). Its user can restore or delete it in the plugin
  ([ADR 0020](../../docs/adr/0020-the-gateway-asks-the-controller-deletes-disks.md)); a volume
  whose workspace was deleted before its owner was recorded is removed by hand.
- **A volume nothing uses is deleted for good after `config.keptDisks.days` days** (default 14;
  0 or no `keptDisks` keeps it for ever;
  [ADR 0036](../../docs/adr/0036-kept-disks-are-deleted-after-some-days.md)). This also turns on
  with an upgrade that takes the chart's new default: set 0 first if you don't want that.
  - The days count from the annotation `workspaces.lhns.github.io/kept-since`, which the
    controller puts on a volume when it first sees it without a workspace of its name, and removes
    as soon as one uses or restores it. A volume kept before the upgrade counts from then.
  - `kept-until` beside it is the day it goes. Raising the setting moves it out; lowering it never
    brings it closer than 24 hours. To keep one volume longer, edit `kept-until` to a later time:
    a change of the setting computes it anew.
  - A date that passed while the controller was not running is moved to a day after it is back,
    once, so that a volume can still be restored (`kept-grace`).
  - The marks name the volume they were written on (`kept-volume`): a volume restored from a
    backup starts counting anew.
  - Volumes without the owner's label, home servers' and LiteLLM's are never touched.
  - Restoring the cluster from a backup gives workspaces new UIDs. A volume whose workspace exists
    again is left alone; one restored without its `Workspace` counts as kept, from then on.
- The controller deletes nothing but those volumes and the `DiskDeletion`s that ask for it.
- Sandboxes have no DNS; their proxy resolves names. After an update from a version with DNS,
  stop and start running workspaces: they can't find their proxy until then.
- Proxies reach the internet on port 443 only, and put a grant's secret into HTTPS requests only.
- A workspace can't take the name of a Service in the namespace.
- A changed grant restarts the proxy. A grant that adds a variable, and a changed profile, reach the
  sandbox at its next start; the status says so for variables.
- A changed value inside a grant's Secret needs a restart of `deployment/<name>-proxy`.
- Who may write a `Workspace` chooses its owner and grants: leave that to administrators. Users
  go through the gateway.
- A home server and its small volume exist per workspace owner, also without the gateway.
  Deleting a `User` removes them; it comes back while the user has workspaces.
- Workspace names must not start with `home-`.
