# Decisions

One file per decision that is hard to reverse or shapes the rest. An accepted decision isn't edited; a new one replaces it. *Proposed* means the owner hasn't confirmed it yet.

| ADR | Decision | Status |
| --- | --- | --- |
| [0001](0001-run-the-whole-harness-in-the-sandbox.md) | Run the whole harness in the sandbox | Proposed |
| [0002](0002-long-lived-workspaces-first.md) | Long-lived workspaces first | Proposed |
| [0003](0003-one-session-server-per-pod.md) | One session server per pod | Proposed |
| [0004](0004-paseo-as-the-first-frontend.md) | Paseo as the first frontend | Proposed |
| [0005](0005-acp-as-the-exit-door.md) | ACP as the exit door | Proposed |
| [0006](0006-keep-gvisor.md) | Keep gVisor | Proposed |
| [0007](0007-a-workspace-resource-and-controller.md) | A `Workspace` resource and its controller | Accepted |
| [0008](0008-callguard-in-the-harness-hooks.md) | callguard in the harness hooks | Proposed |
| [0009](0009-subscription-logins-stay-in-the-pod.md) | Subscription logins stay in the pod | Proposed |
| [0010](0010-iron-proxy-for-other-secrets.md) | iron-proxy for all other secrets | Accepted |
| [0011](0011-choose-the-open-model-harness-by-test.md) | Choose the open-model harness by test | Proposed |
| [0012](0012-a-helm-chart-for-the-static-part.md) | A Helm chart for the static part | Accepted |
| [0013](0013-users-from-authelia-sandboxes-owned-by-users.md) | Users come from Authelia and own sandboxes | Proposed |
| [0014](0014-one-identity-and-proxy-per-sandbox.md) | One identity and one proxy per sandbox | Accepted |
| [0015](0015-ssh-with-short-lived-certificates.md) | SSH with short-lived certificates | Proposed |
| [0016](0016-shape-of-the-workspace-resource.md) | Shape of the `Workspace` resource | Accepted |
| [0017](0017-one-front-door-and-one-api.md) | One front door and one API | Accepted |
| [0018](0018-litellm-for-paid-models.md) | LiteLLM for paid models, one key per workspace | Accepted |
| [0019](0019-a-user-resource-with-a-home-server.md) | A `User` resource with a home server | Accepted |
| [0020](0020-the-gateway-asks-the-controller-deletes-disks.md) | The gateway only asks for a kept disk to be deleted | Proposed |
| [0021](0021-api-keys-for-tools-outside.md) | API keys for tools outside | Proposed |
| [0022](0022-call-it-a-sandbox.md) | Call it a sandbox | Proposed |
| [0023](0023-the-home-server-holds-no-work.md) | The home server holds no work | Proposed |
| [0024](0024-github-sign-in-in-the-sandbox.md) | GitHub sign-in in the sandbox | Superseded by 0035 |
| [0025](0025-a-content-security-policy-at-the-gateway.md) | A Content-Security-Policy at the gateway | Proposed |
| [0026](0026-names-per-user.md) | Sandbox names belong to their user | Proposed |
| [0027](0027-sign-in-through-a-dialog.md) | Sign in through a dialog | Proposed |
| [0028](0028-sign-ins-are-a-plugin-of-their-own.md) | Sign-ins are a plugin of their own | Proposed |
| [0029](0029-sandboxes-install-packages.md) | Sandboxes install packages from public registries | Proposed |
| [0030](0030-a-project-comes-and-goes-with-its-sandbox.md) | A project comes and goes with its sandbox | Proposed |
| [0031](0031-accounts-belong-to-users-litellm-uses-them.md) | Accounts belong to users, LiteLLM uses them | Proposed |
| [0032](0032-a-sign-in-service-makes-account-tokens.md) | A sign-in service makes account tokens | Proposed |
| [0033](0033-a-sandbox-holds-any-number-of-projects.md) | A sandbox holds any number of projects | Accepted |
| [0034](0034-the-home-server-adds-projects.md) | The home server adds projects | Proposed |
| [0035](0035-git-servers-and-accounts-per-sandbox.md) | Git servers and accounts are chosen per sandbox | Proposed |
| [0036](0036-kept-disks-are-deleted-after-some-days.md) | Kept disks are deleted after some days | Proposed |
| [0037](0037-anthropic-accounts-get-all-of-claude-code.md) | Anthropic accounts get all of Claude Code | Proposed |
| [0038](0038-running-sandboxes-follow-the-accounts.md) | Running sandboxes follow the accounts | Proposed |
| [0040](0040-a-second-frontend-beside-paseo.md) | A second frontend beside Paseo | Proposed |
| [0041](0041-projects-are-a-job-of-the-platform.md) | Projects are a job of the platform | Accepted |
| [0042](0042-general-changes-live-in-a-paseo-fork.md) | General changes to Paseo live in a fork | Accepted |
| [0043](0043-projects-are-in-both-servers-of-a-sandbox.md) | Projects are in both servers of a sandbox | Accepted |
| [0044](0044-the-platform-runs-on-the-paseo-fork.md) | The platform runs on the Paseo fork | Proposed |
| [0046](0046-my-setup-is-files-and-a-script.md) | My setup is files for the home, and a script | Accepted |
| [0047](0047-one-paseo-server-with-its-own-sign-in.md) | One Paseo server with its own sign-in | Proposed |
