# 0036 Kept disks are deleted after some days

Status: Proposed (2026-12-26)

## Context

A deleted sandbox's volume stayed until its user deleted it, so they piled up. The owner wants them gone after 14 days (spec S5). This deletes users' files without anyone asking at that moment, so a wrong deletion must not be possible from a stale date, a changed setting or a race.

## Decision

- `keptDisks.days` in the config; 0 or absent keeps volumes for ever. The chart's values say 14.
- The controller writes on each volume that no workspace of its name uses: `kept-since`, `kept-until` `kept-days`, the setting it used, and `kept-volume`, the volume's UID, so that marks copied onto another volume (a restore from a backup) don't count. A workspace of that name removes all three; a restore does so in the patch that takes the volume over. The count never comes from the volume's age or from a status.
- Anything missing or unreadable, or a `kept-since` in the future, starts the count anew. A lowered setting never brings a date closer than 24 hours; keeping `kept-days` beside the date is what tells the two apart. While disks are kept for ever nothing is written, so turning it on starts every count then.
- A date that passed before the controller process started moves to 24 hours after it first looks, once per `kept-since` (`kept-grace`): after an outage users can still restore. Once, so that a controller that restarts often can't put a deletion off for ever.
- When a date has passed, the controller creates a `DiskDeletion` of its own, carrying `kept-since` in an annotation (which no older CRD drops). It passes every check of a user's request (ADR 0020), and also: the setting is on, no workspace of that name exists, the volume has the same `kept-since`, and its date has passed under the current setting. The delete is bound to the volume's UID and resourceVersion.

## Consequences

- The controller may now create `DiskDeletion`s. The gateway's rights don't change.
- A workspace that waits for the name of a kept volume, without restoring it, holds the volume.
- A user with no `User` object keeps their volumes.
- A second outage that outlasts that day gives no further one.
- A controller rolled back to before this treats a request still waiting as a user's own.
- With an older `User` CRD the date is not shown, and the volumes are deleted all the same.
