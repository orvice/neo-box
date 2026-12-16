# AGENTS.md

Guidance for coding agents working in this repository.

## Build & Run

```bash
# Backend (needs PostgreSQL on localhost:5432, see store.db in config.yaml)
cp .env.example .env && export $(grep -v '^#' .env | xargs)
go run ./cmd/neobox          # HTTP on :8080

# Frontend
cd front && npm install && npm run dev   # :5173, proxies /api and /ping to :8080

make build   # bin/neobox
make test    # go test ./...
make buf     # buf generate + protoc-go-inject-tag
make ent     # go generate ./internal/ent
make lint    # buf lint + buf format check + golangci-lint
```

After changing any `.proto`, run `make buf` and commit the generated Go
(`pkg/proto/`) and TypeScript (`front/src/gen/`) output. After changing an
ent schema (`internal/ent/schema/`), run `make ent` and commit
`internal/ent/`. Never hand-edit generated code.

Repository tests need `NEOBOX_TEST_POSTGRES_DSN` (e.g.
`postgres://neobox:neobox@localhost:5432/neobox?sslmode=disable`) and skip
without it; `internal/repo/internal/pgtest` gives each test its own schema.

## Architecture

Module: `go.orx.me/apps/neo-box`. Monorepo: Go backend at the root, React
dashboard in `front/`, protobuf contracts in `proto/`. The stack mirrors
`orvice/butter`: Butterfly (`butterfly.orx.me/core`) + Gin + ConnectRPC +
PostgreSQL via ent on the backend, Vite + React 19 + TanStack Router/Query +
shadcn/ui + Connect-Web on the frontend.

**Backend layers:**
- `cmd/neobox/main.go` — entry point. Builds routes, then hands Butterfly an
  `InitFunc` that runs `Handlers.Bootstrap` after YAML config is loaded.
- `internal/app/` — wiring. `routes.go` registers Connect handlers under
  `/api/<package>.<Service>/*`; `bootstrap.go` wraps the butterfly
  `store.db` connection named by `db_store` in an ent client, migrates the
  schema, seeds the initial admin, attaches repositories to services, and
  starts an hourly purge of expired sessions and OAuth states.
  Routes are registered before config/DB exist, so services receive repos
  through setters and the auth middleware reads the repo from an
  `atomic.Value`.
- `internal/config/` — `AppConfig`, the YAML startup config.
- `internal/application/` — ConnectRPC service implementations. Methods use
  native Connect signatures and satisfy `neoboxv1connect.XxxServiceHandler`.
  Build errors with `connect.NewError` or the `internal/transport/connectx`
  helpers.
- `internal/transport/connectx/` — error helpers and the snake_case JSON
  codec every handler installs via `connectx.HandlerOptions()`.
- `internal/handler/http/` — Gin handlers and middleware. `AuthMiddleware`
  resolves `Authorization: Bearer <token>` to a session (sha256 of the token
  is stored, never the token) and puts user + session on the context. Public
  paths are listed in `isPublicPath`.
- `internal/ent/` — ent schemas in `schema/`; everything else is generated.
- `internal/repo/` — repository interfaces with ent/PostgreSQL
  implementations in `postgres/` subpackages. Repositories return domain
  types; generated ent types do not leave these packages.
- `internal/connection/` — `Service` for Connections across Providers: seals
  secrets, has the Provider verify settings, records health, runs the
  Provider's `Cleanup` before delete. A Provider implements `Type`,
  `Verify`, `Cleanup` (NocoDB's lives in `internal/backup/provider.go`).
  Resources and scheduling stay per Provider (`docs/adr/0003`).
- `internal/auth/provider/` — OAuth login providers (GitHub, Google) behind a
  `Provider` interface and `Registry`. Unrelated to connection Providers.
- `internal/secretbox/` — AES-GCM for stored credentials (key from
  `crypto.encryption_key`).
- `internal/blobstore/` — object storage: S3 (butterfly `store.s3`, selected
  by `storage.s3_store`) or a local directory fallback for development.
- `internal/nocodb/` — NocoDB REST client (v2 base list/create, v3
  meta/data reads and writes), `xc-token` auth, rate limiting, 429/5xx
  retry for reads and 429-only retry for writes.
- `internal/snapshot/` — builds and reads the Snapshot document (streaming
  gzip JSON; format in `format.go`, rationale in `docs/adr/0001` and
  `0005`), and `Restore` rebuilds one into a new Base (`restore*.go`,
  `docs/adr/0004`). Attachment files go through the `Files` interface
  (capture) and `RestoreOptions.OpenFile` (restore); views go through v2
  meta (`restore_views.go`).
  The live round-trip test needs `NEOBOX_TEST_NOCODB_URL`,
  `NEOBOX_TEST_NOCODB_TOKEN` and `NEOBOX_TEST_NOCODB_EMAIL` (the token
  owner's email); an OSS `nocodb/nocodb` container is enough.
- `internal/backup/` — `Manager`: worker queue running snapshots, in-process
  cron for Backup Policies, retention, and one-snapshot-per-Base guarding;
  a separate one-at-a-time queue running restores (`restore.go`). Clients
  of one connection share a rate limiter. `files.go` stores attachment
  files once per user by sha256 and deletes those no snapshot uses.
- `internal/wasabi/` — Wasabi Stats API client (`Authorization: AK:SK`,
  pages until a short page, accepts both the paged-object and bare-array
  response shapes), connection settings, and `EstimateCost` (Wasabi's
  published per-day formula).
- `internal/notify/` — `Service`: per-user notification channels (sealed
  secrets) and the alert log; `Notify` stores an alert once per dedupe key
  and a worker delivers it to every enabled channel. A `Sender` per channel
  type (`Telegram`, via the Bot API). Raisers depend on `notify.Notifier`:
  `connection.Service.RecordStatus` (health turned to error),
  `backup.Manager` (scheduled snapshot or restore failed),
  `hetzneracct.Manager` (a scheduled Hetzner snapshot failed, and the hourly
  inspection's traffic, server, load balancer, budget and idle alerts), and
  `wasabisync.Manager` after each successful sync (`alerts.go`: budget,
  egress over storage, large deletes). The live test
  needs `NEOBOX_TEST_TELEGRAM_BOT_TOKEN` / `NEOBOX_TEST_TELEGRAM_CHAT_ID`.
- `internal/wasabi/configreader.go` — `ConfigReader`: bucket settings through
  the S3 API (aws-sdk-go-v2 per region, plus a SigV4-signed raw request for
  Wasabi's `?compliance`), per-setting errors (`access_denied`,
  `not_supported`); `BucketFindings` flags risky settings.
- `internal/cloudflare/` — Cloudflare API client (bearer token, one rate
  limiter per connection), connection settings, DNS record input and
  validation, and Tunnels (`tunnels.go`; `ingress.go` is the ingress model
  that keeps unknown config keys, and the hostname / path / service
  validation). Reads retry 429/5xx/network errors; writes retry only 429 and
  otherwise return `UncertainError`, never resent. `cftest/` is a stateful
  fake Cloudflare API (tokens with per-account permissions) for client and
  service tests. `rules.go` models the five Zone Ruleset phases
  (`http_request_dynamic_redirect`, `http_request_transform`,
  `http_request_late_transform`, `http_response_headers_transform`,
  `http_request_origin`), reads phase entrypoints, parses/validates typed v1
  action configs, flags unsupported writable fields as read-only, and keeps
  unknown rule fields intact through read-modify-write operations.
- `internal/cloudflareacct/rules.go` — Zone Rules in the Manager: independent
  per-category live reads, per-phase locking (`rules/<acc>/<zone>/<phase>`),
  optimistic snapshot conflict checks (`ErrZoneRuleConflict`), bounded
  reordering around read-only rules, redacted operation logging (header values
  never logged), and quota/entitlement error classification (`docs/adr/0013`).
- `internal/cloudflareacct/` — `Manager`: the "cloudflare" Provider
  (`Verify` accepts a token that reaches the Account through any one of
  account / zones / Workers / Pages reads; it never writes), live reads
  always checked against the connection's Account, DNS changes logged
  before they are sent (`dns.go`), and Worker / Pages addresses with
  per-source issues (`resources.go`), and cloudflared Tunnels
  (`tunnels.go`): list / create / delete / token / connection cleanup, and
  public hostnames edited by read-modify-write of the whole config under a
  per-Tunnel lock, with optional CNAME create/delete through the DNS path.
  Worker and Pages management (`worker_manage.go`, `pages_manage.go`):
  every change goes through `operate` (`operations.go`), which logs a
  pending `cloudflare_resource_operations` row first (no row, nothing sent),
  sends once, and finishes the row; no-op changes return `noChange()`
  unlogged; read-modify-write holds `lockResource` (`worker/<acc>/<name>`,
  `pages/<acc>/<project>`). Secret values never reach the log.
  Pages (`pages_manage.go`, `internal/cloudflare/pages.go`) also covers the
  live deployment marker (`CanonicalDeployment.ID` → `PagesDeployment.IsLive`,
  production only), deployment stages and build logs (`PagesDeploymentDetail`,
  `PagesDeploymentLogs`: plain reads needing Pages Read that store and log
  nothing, last 2000 lines, 404 split into project / deployment missing,
  a log-less deployment is an empty log), `build_caching` in
  `UpdatePagesProject` (`settingsOf` keeps it `null` while Cloudflare says
  nothing) and `PurgePagesBuildCache`, custom domain validation data
  (`PagesDomain.ValidationData` / `VerificationData`),
  `RetryPagesDomainValidation` (active → `noChange`), `DeletePagesDomain` with
  `deleteDNS` (reuses `removeCNAMETo`: only a CNAME to `<project>.pages.dev`
  is deleted, DNS failure is reported in `PagesDomainResult.DNS`), and the
  runtime view (`PagesEnvironmentConfig` bindings keep raw JSON only to read
  names; `withoutSecrets` blanks their settings) with
  `UpdatePagesRuntimeConfig` (`update_runtime_config`, sends only the
  compatibility date / flags / `fail_open` / `always_use_latest_compatibility_date`
  / `placement` keys, never `env_vars`; `placement_mode` is `smart` or `""`,
  `off` is accepted and read back as `""`, `usage_model` is read only).
  `PagesProject` also carries read-only metadata, read from every place
  Cloudflare may put it: `WranglerManaged()` (a non-empty
  `wrangler_config_hash` on the project or in either `deployment_configs`
  environment, only compared with `""`), `BuildImageMajorVersion()`
  (`build_config`, then production, then preview), `UsesFunctionsEnabled()`
  (the project's `uses_functions`, else the canonical deployment's) and
  `WebAnalyticsTag`. The
  Web Analytics token is deliberately not decoded, and `UpdatePagesProject`
  sends `BuildConfig.Patch()` (editable keys only), so none of it is sent
  back, shown or logged.
  `PrunePagesDeployments` (`prune_deployments`) deletes old deployments in
  bulk: it reads the project first (a failed read refuses the prune), scans
  at most 5 pages of 25 (`truncated` beyond that), never deletes the live
  production deployment or a running build, keeps the newest `keep_latest` of
  each environment, takes the oldest `max_delete` (default 20, at most 50)
  of the rest and never passes `force`. `dry_run` takes no lock, sends no
  write and logs nothing; a real run holds `pagesLock`, logs one summary
  operation, deletes one by one with a time limit each, reports each failure
  in the result without stopping, and stops early on a permission error.
  A Git project's auto-build policy is `PagesSourceConfig`
  (`pages.go`; keeps the raw `source.config` so `PatchBody` sends back every
  key it does not know) edited by `UpdatePagesGitBuildConfig`
  (`update_git_build_config`; refuses Direct Upload with `ErrNotGitProject`,
  never sets `production_branch`; patterns via `NormalizeGitPatterns`).
  `TriggerPagesDeployment` (`trigger_deployment`) POSTs the branch as
  multipart (`Client.sendForm`) and uploads nothing. `SetPagesEnvVars`
  (`set_env_vars`) writes a validated batch in one PATCH and `SyncPagesEnvVars`
  (`sync_env_vars`, `dryRun` writes and logs nothing) copies plain text
  variables between environments, skipping secrets and never replacing a
  target secret; the log keeps names, types and counts only. The Pages list
  (`resources.go` `PagesProject`) takes source, production branch and the
  newest production deployment's stage from the list response itself: no
  per-project call.
  A Zone's `permissions` describe the token owner, not the token, so they
  can only rule DNS edits out.
- `internal/cloudflare/email.go` — Email Routing client: Zone settings and the
  DNS it needs, rules, catch-all, and the Account's destination addresses
  (reads retry; writes never resent), plus the rule input checks
  (`ValidateEmailRuleInput`), `ReadOnlyReason` and `Same`. The fake lives in
  `cftest/email.go`.
- `internal/cloudflareacct/email.go` — Email Routing in the Manager: the live
  read (`EmailRouting`), enable (never disable), rule / catch-all / destination
  address changes. Every write goes through `operate` as an `email_routing`
  operation (`docs/adr/0011`); forwards need a verified address; rules sending
  to a Worker or owned by wrangler are refused; deleting an address checks the
  named Zone's rules and catch-all. Locks: `email/<acc>/<zone>` and
  `email/<acc>/addresses`.
- `internal/cloudflare/graphql.go` and `email_logs.go` — Email Routing logs
  through Cloudflare's GraphQL Analytics API (`POST /graphql`, dataset
  `emailRoutingAdaptive`). GraphQL answers in `{data, errors}` not the REST
  envelope, and reports a token without access as a 200 with an `authz`
  error, which `readGraphQL` turns into a 403 `APIError` so the usual
  classification applies; the query is a POST retried like a read.
  `EmailLogQuery.Validate` enforces the 31-day retention and the 500 limit.
  `Account.EmailLogs` (`cloudflareacct/email.go`) is a plain read: it needs
  Analytics Read, stores nothing and logs nothing (`docs/adr/0012`). The fake
  GraphQL lives in `cftest/graphql.go`.
- `internal/wasabisync/` — `Manager`: one sync at a time; 12-month backfill in
  30-day chunks that resumes after failures, daily run at 02:30 UTC from the
  last synced day, `Refresh` for the last 7 days, catch-up at startup. Also
  the "wasabi" connection Provider (`Activate` queues the first sync).
- `internal/porkbun/` — read-only Porkbun API v3 client (`X-API-Key` /
  `X-Secret-API-Key` headers plus standard JSON body auth, conservative
  per-connection rate limiter, 429/5xx/network read retries, defensive decoders
  for mixed integer/string flags and DNSSEC/glue response shapes), connection
  settings, and `pbtest/` stateful fake server.
- `internal/porkbunacct/` — `Manager`: the read-only "porkbun" Provider
  (`Verify` calls `POST /ping`; `Cleanup` drops the in-memory limiter; no
  provider database tables or background work), live domain portfolio listing
  with summary counts and filtering, plus per-domain nameservers, DNS records,
  URL forwards, DNSSEC DS records and glue records.
- `internal/hetzner/` — Hetzner Cloud API client wrapping `hcloud-go/v2`
  (configurable `Endpoint`, per-connection token-bucket ~5 req/s burst 15,
  SDK exponential backoff retries on 429/5xx for reads; `Options.NoRetry`
  builds the write client with `MaxRetries=0` so a write is never blindly
  resent), connection settings, pagination helpers, and
  auth/permission/rate-limit classification (`IsUncertain` = outcome unknown).
  `hetznertest/` is a stateful fake Hetzner REST API for client and service
  tests; `writes.go` adds the write endpoints, async actions
  (`SetActionMode`), read-only projects (`Project.ReadOnly` → 403 on
  writes) and request recording (`WriteRequests`, `CountRequests`).
- `internal/hetzneracct/` — `Manager`: the `hetzner_cloud` Provider (`Verify`
  lists one server page), live reads for Overview (concurrent aggregation,
  partial-read issues, EUR net monthly cost estimate, in-memory findings),
  servers (list, detail, metrics windows), volumes, user-owned images,
  firewalls, networks, load balancers, primary/floating IPs and SSH keys. On
  HTTP 401 during a live read, marks connection health error and returns
  `CredentialsRejectedError` (`docs/adr/0015`). Day-2 writes
  (`docs/adr/0016`): `operations.go` has `operate` (lock the resource →
  load and plan → **log pending** → send once → wait for the Hetzner Action →
  finish the row), `server_manage.go`, `firewall_manage.go`,
  `storage_manage.go` (snapshots, volumes, SSH keys), `validate.go` (inputs and
  the firewall rule-edit logic `ApplyRuleChanges`), `snapshot_policy.go`
  (policies and the in-process cron scheduler: `Manager.Start`/`Wait`,
  `RunSnapshotPolicy`, retention pruning). Background inspection
  (`docs/adr/0017`): `inspect.go` (`InspectAll` / `InspectConnection`, run by
  the same cron hourly and once at start via `Config.InspectOnStart`; collects
  the billable lists with `Account.collect`, which `Overview` shares, and
  raises the alerts through `notify.Notifier`) and `daily.go` (Daily
  Snapshots: `SyncDailySnapshot`, `DailySnapshots`, `IncompleteError`).
  `Config.InspectSchedule` overrides the schedule (`-` turns it off). The
  connection settings add `monthly_budget_eur` and `alerts_enabled`
  (`hetzner.ConnectionConfig`, both optional). `Cleanup` unschedules and
  deletes the connection's operations, policies, daily snapshots and
  inspection state. `internal/repo/hetzner/` is the repository (postgres via
  ent, memory for tests).
- `internal/telegram/` — lightweight zero-dependency Telegram Bot API HTTP
  client (token redaction, 429 retry, HTML escaping/truncation, and
  `tgtest/` fake Bot API server).
- `internal/tgbot/` — system-level Telegram bot for read-only Connection
  viewing (`/connections`, `/status`, `/unbind`, `/help`), defaulting to
  multi-pod stateless webhook mode (`POST /api/telegram/webhook`, verified
  via `X-Telegram-Bot-Api-Secret-Token`, bypassing Bearer auth via
  `isPublicPath`) with optional `polling` mode for local dev. Private chats
  only; binds via single-use hashed deep link tokens (`telegram_link_tokens`)
  stored in PostgreSQL alongside `telegram_bindings` (`docs/adr/0014`).

**User center** (`proto/neobox/v1/auth.proto`, `AuthService`): password
login, OAuth login (`BeginOAuthFlow` → provider → `CompleteOAuthFlow`, CSRF
state single-use in `oauth_states`), `Me`, `Logout`, self-service
`UpdateProfile` / `ChangePassword`, and admin-only `ListUsers` /
`CreateUser` / `UpdateUserPassword` / `SetUserDisabled`. Roles are `admin`
and `user`. Sessions live in the `auth_sessions` table; expired rows are
ignored by lookups and purged hourly.

**Connections** (`proto/neobox/v1/connection.proto`, `ConnectionService`):
list / get / create / update / delete / test for every Provider. Provider
settings are typed oneofs (`NocoDBConnectionSettings` in, `...Config` out);
secrets are write-only. Scoped to the calling user.

**NocoDB backups** (`proto/neobox/v1/nocodb.proto`, `NocoDBService`): live
Base listing joined with policy + latest snapshot, `UpsertBackupPolicy`,
async `CreateSnapshot` (poll `GetSnapshot`), `ListSnapshotRecords` for
browsing, and `GET /api/nocodb/snapshots/:id/download` for the raw
`.json.gz`. Async `RestoreSnapshot` (poll `GetRestore`; `ListRestores`)
rebuilds a succeeded snapshot into a new Base on any of the caller's NocoDB
connections; rows live in `nocodb_restores`. `connection_id` must be the
caller's NocoDB connection.

**Wasabi usage** (`proto/neobox/v1/wasabi.proto`, `WasabiService`):
overview (newest account totals, cost estimate, sync state), buckets with
their newest day (gone buckets flagged `deleted`), daily usage of the
account or a bucket (each bucket with its stored settings and findings),
the cost breakdown (`wasabi.CostBreakdown`: the
estimate's period by active / deleted / 1 TB minimum and by bucket), and
"sync now". Days are UTC `YYYY-MM-DD` strings.
`connection_id` must be the caller's Wasabi connection. The live Stats API
test needs `NEOBOX_TEST_WASABI_ACCESS_KEY` / `NEOBOX_TEST_WASABI_SECRET_KEY`.

**Cloudflare** (`proto/neobox/v1/cloudflare.proto`, `CloudflareService`):
Zones, DNS records, Workers, Pages projects and Tunnels read live (search
and paging cover the whole list), Tunnel create / delete / token /
connection cleanup and public hostname add / update / delete (with optional
DNS record; a DNS problem is reported beside the saved route, not an error),
DNS create / update (partial, keeps unshown fields) /
proxy switch / delete for A, AAAA, CNAME, TXT, MX, NS, SRV, CAA, and
`ListCloudflareDNSOperations` (rows in `cloudflare_dns_operations`).
Worker management (`GetCloudflareWorker`, workers.dev, custom domains,
routes, cron triggers, secrets, version rollback, delete) and Pages
management (project get / create / update / delete, deployments list /
retry / rollback / delete / bulk prune, domains, env vars, build caching, purge
build cache, domain validation retry, runtime config) all return
`CloudflareChangeResult` (`changed`, `operation`, `operation_log_error`),
Email Routing (GetCloudflareEmailRouting, ListCloudflareEmailAddresses,
EnableCloudflareEmailRouting, rule create / update / delete,
SetCloudflareEmailCatchAll, destination address create / delete) also returns
CloudflareChangeResult; there is no disable,
and `ListCloudflareResourceOperations` lists their log. `ListCloudflareEmailLogs`
reads a Zone's Email Routing events (31 days, needs Analytics Read) and
changes nothing, as do `GetCloudflarePagesDeployment` (stages, live marker)
and `GetCloudflarePagesDeploymentLogs` (build log; Pages Read). No code
upload.
`connection_id` must be the caller's Cloudflare connection. A missing
permission is PermissionDenied, a rejected token FailedPrecondition (never
Unauthenticated, which signs the user out), an unconfirmed write Unknown.

**Porkbun** (`proto/neobox/v1/porkbun.proto`, `PorkbunService`): strictly
read-only live queries for domains (portfolio summary, search, filter, paging),
per-domain nameservers, DNS records, URL forwarding rules, DNSSEC DS records
and glue records. No edits or billable calls. `connection_id` must be the
caller's Porkbun connection; rejected keys return FailedPrecondition (never
Unauthenticated) and mark the connection error.

**Hetzner Cloud** (`proto/neobox/v1/hetzner.proto`, `HetznerService`):
live reads for one Hetzner Cloud project plus Day-2 writes (below).
Reads: `GetHetznerOverview`
(counts, EUR net monthly cost estimate with completeness flag, findings,
partial-read issues), `ListHetznerServers` / `GetHetznerServer` /
`GetHetznerServerMetrics` (1h / 24h / 7d / 30d CPU, disk, network series),
`ListHetznerVolumes`, `ListHetznerImages` (snapshots and backups only),
`ListHetznerFirewalls`, `ListHetznerNetworks`, `ListHetznerLoadBalancers`,
`ListHetznerPrimaryIPs`, `ListHetznerFloatingIPs`, `ListHetznerSSHKeys`.
`connection_id` must be the caller's Hetzner Cloud connection; a rejected token
returns FailedPrecondition (never Unauthenticated) and marks the connection
error. Integration tests use `hetznertest.Server` with `hetzneracct.Config.Endpoint`
injection (same seam as Cloudflare `cftest`).

Hetzner writes (every one returns `HetznerOperationResult`: the log row,
`no_change`, `completed`): `PowerHetznerServer`, `SetHetznerServerBackups`,
`SetHetznerServerProtection`, `UpdateHetznerServer` (name + labels),
`EditHetznerFirewallRules` (add/update/delete changes with the rule the caller
saw; a stale `expected` is `Aborted`; read-modify-write under a per-firewall
lock), `ApplyHetznerFirewall` / `RemoveHetznerFirewall` (servers or label
selectors), `CreateHetznerSnapshot` / `DeleteHetznerSnapshot` (user-owned
snapshots only), `AttachHetznerVolume` / `DetachHetznerVolume` /
`ResizeHetznerVolume` (grow only), `CreateHetznerSSHKey` /
`DeleteHetznerSSHKey`; snapshot policies: `GetHetznerSnapshotPolicy`,
`ListHetznerSnapshotPolicies`, `UpsertHetznerSnapshotPolicy`,
`DeleteHetznerSnapshotPolicy`; log: `ListHetznerResourceOperations`; cost
history: `ListHetznerDailySnapshots` (`days` 1–366, default 30) and
`SyncHetznerDailySnapshot` (reads now, replaces today's row, never writes at
Hetzner).
Rules: a Read-only token is accepted for connecting and reading, and a 403 on
a write is `PermissionDenied` with a Read & Write hint (never marks the
connection error); the operation is logged `pending` **before** it is sent (no
log, no send); writes are never retried except on 429; an uncertain outcome
(5xx, timeout, Action not finished in time) is logged `unknown` and not
resent; a busy resource (another change in flight) is `Aborted`. Snapshot
policies run from an in-process cron in the `Manager` (started from
`internal/app` bootstrap, stopped in `Shutdown`); scheduled snapshots are
labelled `neobox/scheduled-snapshot` + `neobox/server-id` and only those are
pruned; failures send a `notify` Alert.

**Notifications** (`proto/neobox/v1/notification.proto`,
`NotificationService`): channel list / create / update / delete / test
(settings are a typed oneof, secrets write-only) and `ListAlerts`. Scoped
to the calling user. The dashboard page is Settings → Notifications.

**Telegram Bot** (`proto/neobox/v1/telegram.proto`, `TelegramService`):
`GetTelegramBotStatus`, `CreateTelegramLinkToken`, `UnbindTelegram`. Scoped
to the calling user; links a private Telegram chat to the server-wide bot
for read-only Connection viewing. The dashboard page is Settings → Telegram
Bot.

**Frontend** (`front/`): `src/api/transport.ts` is the Connect transport
(binary protobuf, Bearer interceptor, redirect to `/sign-in` on
Unauthenticated). `src/api/*.ts` wrap generated clients with React Query
hooks. `src/stores/auth-store.ts` (Zustand) holds token + user. Routes under
`src/routes/_authenticated/` require a token. Connections live under
`/connections` (`?provider=` filters); `src/features/connections/` holds the
Provider registry: `provider-info.ts` (key, label, icon; used by the sidebar)
and `providers.ts` (each Provider's form, card summary, and detail page from
its feature folder). Cloudflare's logic lives in `src/features/cloudflare/`
`addresses.ts`, `dns.ts`, `access.ts`, `tunnels.ts`, `email.ts`,
`email-logs.ts`, `zone-rules.ts` and `manage.ts` (input checks, status and log wording, Pages stages,
domain diagnostics, runtime and bindings helpers), each
with a Vitest test; Email Routing UI is in `email-routing-tab.tsx`
(`email-rules.tsx`, `email-addresses.tsx`), the zone page's Email logs tab
is `email-logs-tab.tsx`, and Zone Rules UI is in `zone-rules-tab.tsx`
(`zone-rule-dialog.tsx`). `worker-page.tsx`
and `pages-project-page.tsx` are the management pages (the Pages page also
has `pages-deployment-sheet.tsx`, the stages and build log drawer, and
`pages-runtime.tsx`, the Runtime tab with the read-only bindings, Smart
Placement and "always latest date"; `pages-prune.tsx`, the two-step prune
dialog; `pages-wrangler-alert.tsx`, the notice for Wrangler-managed projects); they share
`manage-dialogs.tsx` (`FormDialog`, `ConfirmChangeDialog`). Hetzner Cloud's UI
lives in `src/features/hetzner/` (connection form/summary, Overview, Servers
with nested server detail and metrics charts, Storage, Networking, SSH Keys,
Operations; pure helpers in `format.ts`, `servers.ts`, `server-metrics.ts`,
`storage.ts`, `networking.ts`, `ssh-keys.ts`, `manage.ts` (power actions,
form validation, status wording) and `firewall-rules.ts` (rule drafts and the
diff into add/update/delete changes), each with Vitest tests). Day-2 UI:
`server-actions.tsx` and `snapshot-policy.tsx` on the server page,
`firewall-editor.tsx` in Networking, `storage-actions.tsx` in Storage,
add/delete in `ssh-keys-tab.tsx`, `operations-tab.tsx`; the Overview's monthly
cost trend chart is `cost-trend-card.tsx` with its pure helpers (chart rows,
trend, ticks, budget parsing) in `cost-trend.ts` and a Vitest test; dialogs reuse
Cloudflare's `FormDialog`/`ConfirmChangeDialog` through `change-dialogs.tsx`.
React Query hooks in `src/api/hetzner.ts` use a 30s `staleTime`, manual
refresh per tab, and `useHetznerChanges` (every write invalidates the whole
connection).

## Conventions

- Proto package `neobox.v1`, Go package alias `neoboxv1`. `buf lint`
  STANDARD rules apply: each RPC gets its own request/response message.
- Name enums without an acronym run (`CloudflareRecordAccess`, not
  `CloudflareDNSAccess`): protobuf-es strips value prefixes only when the
  name converts back to the prefix buf requires.
- Storage has its own ent schema; don't persist proto messages directly or
  add storage tags to `.proto` files.
- Every new Connect service: implement in `internal/application`, register in
  `internal/app/routes.go`, add a typed client + hooks in `front/src/api/`.
- A new Provider: add its settings/config messages to the oneofs in
  `connection.proto` (and a case in `internal/application/connection_service.go`),
  implement `connection.Provider` and `Register` it in bootstrap, and add
  entries to `provider-info.ts` and `providers.ts` in the frontend.
- Frontend uses npm (`package-lock.json` is tracked); prettier config in
  `front/.prettierrc`.
- Charts use shadcn `chart` (recharts). Series colors come from the dataviz
  reference palette (categorical slot 1 blue, slot 2 orange), with separate
  light and dark steps validated on the card surfaces (`#ffffff`,
  `#020919`). Every chart has a table view, a crosshair tooltip, solid
  hairline grid, and 2px lines with ~10% fills. Byte axes use `byteTicks`
  for round base-2 ticks. See `front/src/features/wasabi/usage-charts.tsx`.

## Domain

See `CONTEXT.md` for the domain language and `docs/adr/` for decisions.

## Agent skills

### Issue tracker

Issues live in GitHub Issues (`orvice/neo-box`, via the `gh` CLI). See `docs/agents/issue-tracker.md`.

### Triage labels

Five canonical roles using default label strings (`needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`). See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: one `CONTEXT.md` + `docs/adr/` at the repo root. See `docs/agents/domain.md`.
