# ADR 0015: Hetzner Cloud read-only live provider

Status: accepted (2026-12-11); the read-only scope is extended by
[ADR 0016](0016-hetzner-day-2-operations.md)

## Context

Neo Box users with infrastructure on Hetzner Cloud had to use the Hetzner
Console for project inventory, metrics, and spend visibility. We needed a
Provider that fits ADR 0003 (generic Connections, provider-specific resources)
and the live-read pattern established by Cloudflare and Porkbun: no shared
resource tables, no background sync, credentials verified on save.

Hetzner exposes a large REST surface (compute, storage, networking, pricing,
metrics) with a ~3,600 requests/hour per-project limit. We had to choose how
to call it, what to persist, how to estimate cost, and how auth failures should
affect connection health and the signed-in user.

## Decision

- **Read-only live reads; nothing persisted beyond the Connection.**
  - Provider key `hetzner_cloud` (enum `PROVIDER_HETZNER_CLOUD`). One
    Connection is one Hetzner Cloud Project; settings are an empty config plus
    a write-only `api_token` sealed with `secretbox`.
  - `Verify` calls `GET /servers?per_page=1` (empty projects succeed). `Cleanup`
    drops the in-memory rate limiter only.
  - `HetznerService` RPCs read resources when invoked; there is no provider
    database schema and no periodic sync. Deleting a Connection changes
    nothing at Hetzner.

- **Official SDK with Neo Box–controlled transport.**
  - Use `github.com/hetznercloud/hcloud-go/v2`, not hand-written REST DTOs.
  - Per-connection token bucket (~5 req/s, burst 15) on the HTTP transport;
    SDK exponential backoff retries reads on HTTP 429 and 5xx (and transient
    network errors). Configurable `hetzner.api_endpoint` for tests and fakes.

- **Health and Connect errors on 401 (ADR 0003 revision).**
  - HTTP 401 (`hcloud.ErrorCodeUnauthorized`) during `Verify` or any live read
    records connection health `error` and maps to Connect `FailedPrecondition`,
    never `Unauthenticated` (which would sign the user out).
  - HTTP 403 → `PermissionDenied`; rate limit after retries → `ResourceExhausted`.

- **Overview aggregation tolerates partial failure.**
  - Resource lists and `/pricing` are fetched concurrently (`errgroup`). A
    failure on one category is stored as a **partial read issue** (source +
    message); credential errors still fail the whole Overview.
  - Counts and in-memory **findings** use whatever loaded. The EUR net monthly
    cost estimate is marked **incomplete** when `pricing` failed or any
    billable resource list failed.

- **Estimated Monthly Cost (EUR net).**
  - Computed in memory from live resources and `/pricing` net prices: server
    types by location (fallback to first location price), +automatic backup
    percentage when `backup_window` is set, IPv4 Primary IPs (IPv6 free),
    volume GB × per-GB-month, snapshot `image_size` × per-GB-month (backup
    images are excluded; backup charges use the server surcharge), load balancer
    types by location, floating IPs by type/location.
  - Presented as an estimate excluding VAT and traffic overage; never an invoice.

- **Findings (overview only, not Alerts).**
  - Unattached Volume; unattached Primary or Floating IP; server outgoing
    traffic above 80% of included monthly quota (when quota > 0); server
    status `off` still billed monthly.

- **Images: user-owned types only.**
  - List with `type=snapshot,backup`; responses that are `system` or `app` are
    dropped. Storage UI and image counts reflect Snapshots and Backups the user
    pays for, not Hetzner's public catalog.

- **Server Metrics.**
  - `GetHetznerServerMetrics` maps UI windows (1h / 24h / 7d / 30d) to
    `Server.GetMetrics` start, end, and step; normalize CPU, disk and network
    series for charts. Not stored.

- **Frontend caching.**
  - React Query `staleTime` 30s on Hetzner hooks (`front/src/api/hetzner.ts`);
    each tab offers explicit Refresh to force a new live read.

## Consequences

- Hetzner pages can show stale data for up to ~30s unless refreshed; this
  trades freshness for API quota when switching tabs.
- Cost and findings depend on a successful live read at request time; there is
  no historical billing store or budget alerts (unlike Wasabi).
- Future write operations would need a separate operation log and Action
  polling, mirroring Cloudflare's resource operations.

## Alternatives considered

- **Background sync and stored usage/cost** (Wasabi model): rejected for v1;
  Hetzner has no Stats-style daily API and users asked for live console parity,
  not invoice reconciliation.
- **Hand-rolled REST client**: rejected; the official SDK tracks API changes
  and pagination; Neo Box only wraps transport, limits, and classification.
- **Storing resource snapshots in PostgreSQL**: rejected; duplicates Cloudflare/
  Porkbun live-read ADR 0003 and would stale quickly without a sync job.
- **Mapping 401 to `Unauthenticated`**: rejected; connection credentials are
  not Neo Box session credentials (same rule as Cloudflare and Porkbun).