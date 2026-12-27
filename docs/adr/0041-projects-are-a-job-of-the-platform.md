# 0041 Projects are a job of the platform

Status: Accepted (2026-12-27)

Extends [0040](0040-a-second-frontend-beside-paseo.md) and uses the way of [0038](0038-running-sandboxes-follow-the-accounts.md). Paseo keeps [0034](0034-the-home-server-adds-projects.md) until it is moved over.

## Context

A project takes a sandbox that runs, and that takes minutes. Paseo's home server waits for it; the second interface has no such server, and its browser needed two requests. A tab closed between them left a sandbox without a project. After a restart the home server also waits until a browser is open.

## Decision

- What is asked for is part of the `Workspace` (`spec.projects`), so one request creates the sandbox and its project, and nothing is lost with a browser, a gateway or a sandbox. Only the user API writes it.
- The sandbox gets the list as it gets the accounts: an annotation of its pod, shown as a file. A helper of the image makes each project once, one after another, and then adds the folder to every server it runs, with their own commands: `paseo project create`, and `t3 project add` in the image that has it.
- The helper keeps what it did on the home volume. So it goes on after a restart, and a project the user removes doesn't come back. An entry is a request, not a state to be kept up: it goes when the client takes it off the list.
- How far it is, the helper answers on a port of its own (3775). The gateway asks when a user asks, reaches it over the network `boxes`, and stores nothing. It takes only known words from the answer, by the ID and attempt it wrote itself, and one short text, which is shown as text.

Alternatives:

- *The controller asks and writes the status.* The state would be there for stopped sandboxes too. But the controller reads every Secret, and would then connect to every sandbox.
- *The helper reports by itself.* It would need a way out of the sandbox and a credential, which its agents could use as well.
- *The gateway calls the servers in the sandbox.* It would have to wait for minutes and know both protocols, and a restart would lose the job.
- *A resource per project.* One more kind, with a life of its own beside the sandbox's.

## Consequences

- The network `boxes` is there also without the second interface, against 0040's "nothing differs": the gateway may now connect to every sandbox. kube-vnet doesn't tell ports apart, so that includes Paseo's. Sandboxes still reach nobody through it.
- The state of a stopped sandbox isn't known, and the answer says so.
- An agent can claim any state, for its own sandbox only.
- The gateway doesn't know projects made inside an interface. A name that is taken there shows as a failed project, with a way to use the folder.
- The administrator has to update the CRD of `Workspace` by hand; until then a request with a project is refused, and a sandbox without one is created as before. Sandboxes that run during the update need one stop and start.
- The helper runs only while something is on the list: about 50 MB.
