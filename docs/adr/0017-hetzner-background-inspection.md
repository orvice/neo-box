# ADR 0017: Hetzner Cloud background inspection, cost history and alerts

Status: accepted (2026-12-17)

## Context

Hetzner Cloud pages (ADR 0015, 0016) read live: nothing is noticed unless a
user opens the dashboard. A server that went off, traffic about to be billed
as overage or a cost that crept up stayed invisible. Wasabi already has a
daily sync and Alerts through `notify.Notifier` (`internal/wasabisync/alerts.go`);
Hetzner has no usage history API to sync, only the state of the moment.

## Decision

- **One light job, one cron.** The Hetzner `Manager`'s existing in-process
  cron also runs the inspection, hourly at minute 17 UTC and once at start-up
  (`Config.InspectOnStart`). It reads the billable lists and pricing (7 list
  calls plus pagination per Connection) through the Connection's rate
  limiter, far below Hetzner's 3,600 requests an hour. With alerts off and
  today's snapshot taken it sends no request. Connections in health `error`
  are skipped, so a revoked token is not retried every hour; fixing the
  Connection clears the status.

- **History is only what we write.** Hetzner has no cost or resource history,
  so the inspection stores one Daily Snapshot per Connection and UTC day
  (`hetzner_daily_snapshots`, unique on `connection_id + day`): counts, the
  estimated monthly cost with its breakdown, and outgoing traffic. The first
  inspection of a day writes it; "sync now" replaces it. A partial read stores
  nothing, because a missing list would look like a cost drop in the chart.

- **Alerts are changes, deduplicated by key.** The inspection remembers the
  last server statuses, load balancer health and first-idle days
  (`hetzner_inspection_states`) and raises `notify.Alert`s whose `Key`
  carries the period or resource: traffic per server, month and threshold;
  budget per month; idle resources per ISO week; server and load balancer
  changes per hour. `notify` drops a key the user already has, so repeating a
  run never repeats an alert. The first run only records state, so a server
  that was off before Neo Box looked is not news. A list that failed to load
  neither alerts nor resets its state.

- **Settings are optional and additive.** `monthly_budget_eur` (0 = none) and
  `alerts_enabled` (unset = on) join the Connection config. Connections stored
  before them keep working with alerts on and no budget.

- **Credentials.** A 401 during the inspection goes through the same
  classification as a live read: `connection.Service.RecordStatus` marks the
  Connection `error`, which raises the existing connection alert.

## Consequences

- The trend starts when a Connection is added (or Neo Box first runs); it is
  not backfilled.
- The scheduler still assumes one Neo Box process. Two would double the
  requests but not the alerts, because of the keys.
- Server-down alerts also fire for a shutdown started from Neo Box; the
  Operations tab tells them apart.
