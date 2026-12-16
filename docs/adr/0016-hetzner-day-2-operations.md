# ADR 0016: Hetzner Cloud Day-2 operations

Status: accepted (2026-12-14)

## Context

ADR 0015 made Hetzner Cloud a read-only provider. Users still had to leave
Neo Box for routine changes: power control, snapshots, firewall edits, volume
attachment. Writes differ from reads: a retry can repeat a change, many
changes finish asynchronously as Hetzner Actions, a firewall's rules can only
be replaced as a whole, and a Read-only token must keep working for reading.
Cloudflare's resource operations (ADR 0011) already solved the audit
problem.

## Decision

- **Read-only tokens stay valid.** Connecting and reading need no write
  permission. Hetzner answers a write from a Read-only token with 403; that is
  Connect `PermissionDenied` with a Read & Write hint. It never marks the
  Connection error and never maps to `Unauthenticated`. The refused attempt is
  logged as `failed`.

- **Audit before send.** Every write goes through `hetzneracct.operate`: lock
  the resource, read its current state, build a plan, insert a `pending` row in
  `hetzner_resource_operations`, send, then finish the row (`succeeded`,
  `failed`, `unknown`). If the row cannot be written nothing is sent. A plan
  that changes nothing is neither sent nor logged and returns `no_change`.
  The log keeps before/after summaries, never credentials; an SSH key is
  logged by fingerprint only.

- **No blind retry.** Writes use a client with `MaxRetries=0`
  (`hetzner.Options.NoRetry`); the SDK would otherwise retry 409, 502, 504 and
  timeouts. Only HTTP 429 (rate limited, so not executed) is retried, by
  `hetzneracct` itself. A 5xx, a timeout or an Action that has not finished
  within `ActionTimeout` is `unknown`: it is not resent, the RPC says
  `completed=false` (or returns `Unknown` when the request itself failed) and
  the user is told to refresh.

- **Actions are awaited, with a timeout.** Asynchronous Hetzner Actions are
  polled until success, error or the timeout. There is no background
  continuation: a late finish is seen on the next read.

- **Per-resource in-memory lock.** `operate` takes a `TryLock` on
  `(kind, connection, resource)`; a concurrent change is `Aborted` (`ErrBusy`)
  rather than queued. This serialises the firewall read-modify-write inside one
  process; across processes the `expected` rule comparison protects it.

- **Firewall edits are diffs.** The API replaces all rules. The UI edits a
  draft list and sends add/update/delete changes, each update/delete carrying
  the rule the user saw. The server re-reads the firewall under the lock,
  applies them with `ApplyRuleChanges` and refuses (`Aborted`) when a rule
  differs, so concurrent edits are never overwritten and untouched rules are
  sent back unchanged.

- **Guard rails instead of destructive scope.** No delete of servers, volumes
  or firewalls, no rebuild. Snapshot deletion refuses anything but user-owned
  `snapshot` images; volume resize is grow-only and bounded; server delete and
  rebuild protection are only settable together; `neobox/` labels are reserved.

- **Snapshot policies.** `hetzner_snapshot_policies` (unique per connection and
  server) are scheduled by an in-process `robfig/cron` in the `Manager`
  (loaded in `Start`, unscheduled on Connection cleanup and `Shutdown`).
  Expressions run at most hourly. Each run creates a snapshot labelled
  `neobox/scheduled-snapshot=true` and `neobox/server-id=<id>`, then deletes the
  oldest ones carrying both labels beyond `retention_count`; manual snapshots
  and other servers' snapshots are never candidates. Runs and prunes are logged
  as operations by actor `scheduler`; a failure sets `last_status=failed` and
  sends a `notify` Alert. Multiple Neo Box replicas would each run the schedule
  (the same limitation as `backup.Manager`).

- **Pending rows interrupted by a restart** are marked `unknown` at startup
  (`MarkPendingUnknown`).

- **Cascade.** `Cleanup` of the Connection deletes its operations and policies.

## Consequences

- A Read & Write token can now change a project; the UI states this and
  confirms power, firewall-target and delete actions.
- The operation log is the only place Neo Box remembers a change; it is not a
  complete audit of the project, only of changes made from Neo Box.
- An `unknown` operation needs a human to check Hetzner.
- Long waits happen inside the RPC (bounded by `ActionTimeout`); snapshot
  creation of large disks may report `completed=false`.

## Alternatives considered

- **Retrying writes on 5xx/timeouts**: rejected; many Hetzner actions are not
  idempotent (reboot, resize), so a retry can repeat the change.
- **Requiring a Read & Write token at connect time**: rejected; read-only
  monitoring is a valid use and ADR 0015 users already hold such tokens.
- **Sending whole rule lists from the UI**: rejected; it overwrites concurrent
  edits and rules the UI cannot represent.
- **Hetzner's own backup feature as the schedule**: it only offers daily
  backups with fixed retention and no labels; snapshots with a policy give
  control over cron and retention.
