# Neo Box — Domain Context

Neo Box is a personal system for managing and viewing resources held in
third-party services (cloud providers, SaaS accounts, subscriptions, …) from
one place.

## Terms

- **User** — a person who signs in to Neo Box. Role `admin` can manage other
  users; role `user` manages only their own data. Users sign in with a
  password or an OAuth provider (GitHub, Google).
- **Session** — a bearer token issued at sign-in. Only its sha256 is stored;
  it expires after `auth.session_ttl`.
- **Provider** — a kind of third-party service Neo Box integrates with
  (today: NocoDB, Wasabi, Cloudflare, Porkbun, Google Workspace and Hetzner
  Cloud). Each Provider decides what it
  shows and does for a Connection; Neo Box has no provider-independent model
  of resources. Not to be confused with the OAuth sign-in providers above.
- **Connection** — access to a Provider, owned by one User: a name,
  the Provider's settings, and its credentials. Credentials are encrypted
  with `crypto.encryption_key` and never returned by the API. A Connection
  has a health status (ok / error, with a message), set whenever its
  credentials are checked and by the Provider's background work. Deleting a
  Connection deletes everything the Provider stored for it.

### NocoDB

- **NocoDB Connection** — a Connection whose Provider is NocoDB: one
  self-hosted NocoDB instance (base URL) plus an API token, and the request
  rate the instance tolerates (default 5/s, NocoDB Cloud's limit). A Snapshot run
  rejected with 401/403 marks it error; a successful run marks it ok.
- **Base** — NocoDB's top-level container of tables (a "project"; IDs start
  with `p`). Neo Box does not store Bases; it lists them live from NocoDB.
- **Snapshot** — a point-in-time, read-only capture of one Base: the base
  meta, every table's schema (fields), every record, every link between
  records, every view (with its column settings, filters and sorts), every
  webhook (with its conditions and notification settings), and the attachment
  files the records hold (unless the Base's Backup Policy leaves them out).
  Content is a gzip JSON document in blob storage; metadata (status, counts,
  size) is in PostgreSQL.
- **Attachment file** — the bytes behind an Attachment value. Stored once
  per User by content and shared by every Snapshot that holds it; deleted
  when no Snapshot holds it any more. A file NocoDB can't serve when the
  Snapshot is taken is recorded as missing rather than failing the
  Snapshot.
- **Snapshot trigger** — `manual` (user clicked "Snapshot now") or
  `scheduled` (fired by a Backup Policy).
- **Backup Policy** — per (Connection, Base): enabled flag, cron expression,
  retention N, and whether to include attachment files (on by default; also
  followed by manual Snapshots). After a scheduled Snapshot succeeds,
  scheduled Snapshots beyond the newest N are deleted. Manual Snapshots are
  never pruned.

- **Restore** — a succeeded Snapshot rebuilt into a **new** Base on one of
  the user's NocoDB Connections (by default the Snapshot's own). A Restore
  never changes an existing Base. It brings back tables, fields (links,
  lookups, rollups and formulas included), records, links, and attachments
  (re-uploaded, so with new storage paths) when the Snapshot holds their
  files, views with their column settings, filters and sorts, and webhooks
  with their conditions, always turned off. The user must turn webhooks on
  in NocoDB; non-URL notifications need the target instance's integration.
  It does not bring back original record IDs, created/modified time and by,
  AutoNumber values, User values for people who aren't members of the new
  Base, or views' share links, row colouring and form images. A Restore that
  fails partway leaves its partial Base in NocoDB and records its ID; trying
  again builds another new Base.
- **Restore warning** — one kind of loss in a Restore, grouped by table and
  field with a count, e.g. "Orders / Files: 12 attachments not restored".
  Warnings don't fail a Restore.

A Base has at most one Snapshot pending or running at a time. A Snapshot
can't be deleted while a Restore of it is pending or running.

### Wasabi

- **Wasabi Connection** — a Connection whose Provider is Wasabi: one
  standalone Wasabi account, read through the Stats API with a (preferably
  read-only sub-user) access key. A sync marks it ok or error.
- **Daily usage** — one UTC day of Stats API figures for the account or one
  bucket. Storage figures are a snapshot at midnight UTC; activity figures
  (API calls, egress) cover that day. Neo Box keeps every numeric field.
- **Active storage** — padded object bytes plus metadata: what Wasabi bills
  as stored data, with a 1 TB minimum.
- **Deleted storage** — deleted data still billed because it is younger than
  the minimum storage duration (typically 90 days).
- **Billing cycle** — Wasabi invoices every 30 days from the day the account
  became paid, not per calendar month. A connection may record one cycle's
  start day (its anchor).
- **Estimated cost** — Neo Box's estimate of a billing cycle's storage charge
  (or of the last 30 days without an anchor), from Daily usage and the
  connection's price. Never an invoice; egress is not priced.
- **Cost breakdown** — the Estimated cost's period split by what the charge
  pays for (active storage, deleted storage still billed, the 1 TB minimum)
  and by bucket. Wasabi doesn't say that bucket figures add up to the
  account's, so any difference is shown as unattributed.
- **Budget** — what a user wants to spend on a Wasabi Connection per billing
  cycle (or per 30 days without an anchor). Alerts fire when the Estimated
  cost is on track to go over it, and again when it does.
- **Trend forecast** — the Estimated cost with the days still to come
  following a line fitted to the last 30 days' charges (never below the 1 TB
  minimum), plus the next cycle on the same line.
- **Backfill** — the first sync of a Wasabi Connection, covering the last 12
  months.
- **Bucket settings** — a bucket's configuration as read through the S3 API
  after each sync: versioning, Object Lock, Wasabi compliance, lifecycle
  rules (scope by prefix, size bounds and tags; expiration by days, date or
  expired delete markers; noncurrent version expiry and retention count;
  incomplete multipart abort), policy and ACL, logging, replication, tags.
  Only the latest read is kept. A setting the key may not read is shown as
  such rather than as off. Risky settings are flagged (a public bucket,
  versioning without full old-version expiry, lifecycle rules deleting under
  the 90-day Pay-Go minimum, or lifecycle rules shorter than Object Lock /
  compliance retention) but raise no Alert. "Public" covers the policy and
  ACL; Wasabi's console Public Access Override can't be read.

### Cloudflare

- **Cloudflare Connection** — a Connection whose Provider is Cloudflare: one
  Cloudflare account (its Account ID) and an API token that reaches it. The
  token may hold only some permissions; whatever it lacks shows as missing
  where it is needed, never as an empty account. A token Cloudflare no longer
  accepts marks the Connection error.
- **Visible resources** — the Zones, Workers, Pages projects and Tunnels the token can
  see in the account: not necessarily all the account holds. They are read
  from Cloudflare when a page opens or is refreshed, never stored or synced.
- **Zone** — a domain on Cloudflare, the way into its DNS records. Only Zones
  of the Connection's account are reachable, even when the token sees more.
- **DNS record** — Neo Box adds, changes and deletes A, AAAA, CNAME, TXT,
  MX, NS, SRV and CAA records, and switches the proxy of records Cloudflare
  can proxy; other types are shown but not changed. A change keeps whatever
  the form does not show (comment, tags, settings). A change saved at
  Cloudflare may take a while to reach resolvers.
- **DNS access** — whether the token may change a Zone's records:
  read-only when Cloudflare says so or has refused a change for lack of
  permission, otherwise unknown, since Cloudflare does not tell a token's
  own permissions. Unknown is shown as unknown: changes are offered and
  Cloudflare refuses what the token may not do.
- **DNS operation** — one DNS change started from Neo Box (add, change,
  delete, proxy switch): who started it, when (UTC), the Zone and record, what
  was asked for, the record before and after, and its status. Recorded
  before the change is sent, so a change that can't be recorded isn't made.
  Its status is succeeded, failed, unknown (Cloudflare never answered; it is
  never sent again) or pending (sent, but its outcome could not be
  recorded). Only a succeeded operation has an "after". Changes made
  anywhere else are not DNS operations.
- **Address** — a way to reach a Worker (its workers.dev URL when enabled,
  custom domains, routes) or a Pages project (its pages.dev subdomain, custom
  domains with their status, production deployment URL), as Cloudflare
  reports it; never made up from a name. A route with wildcards is a
  pattern, and a custom domain that isn't active may not answer: neither is
  opened as a URL. Addresses whose source can't be read are reported as
  incomplete.
- **Tunnel** — a cloudflared Tunnel of the Connection's account, read live
  with its status (inactive, degraded, healthy, down) and connectors. A
  Tunnel is *managed remotely* when Cloudflare holds its ingress (created
  here or in the dashboard) and *local* when cloudflared reads a config
  file; only the first can have its hostnames changed here. Neo Box creates
  and deletes Tunnels, cleans up their stale connections, and shows the
  token that runs one without storing it. Deleting a Tunnel leaves DNS
  records that point at it.
- **Public hostname** — a route of a Tunnel's ingress: hostname, optional
  path (a regular expression), and the service requests go to. Routes sit
  before the catch-all, which Cloudflare requires last; a change replaces
  the whole config, so Neo Box reads it first, changes only the route, and
  keeps everything else (origin settings, other keys), one change at a
  time per Tunnel. Adding one can create the hostname's proxied CNAME to
  `<tunnel id>.cfargotunnel.com`; deleting one can delete that CNAME. A
  record that is anything else is never replaced or deleted, and a DNS
  problem never undoes the route: it is reported next to it. Route changes
  are not logged; the DNS records they create are DNS operations.
- **Worker** / **Pages project** — managed without touching code. A Worker's
  workers.dev switch, custom domains, routes, cron triggers and secrets can
  be changed, a version rolled back to (a new deployment of that version to
  all traffic) and the Worker deleted. A Pages project can be created
  (empty), its settings and variables changed, its deployments retried,
  rolled back or deleted, its domains added or removed, and the project
  deleted. Neo Box never uploads code and never changes a Git-connected
  project's production branch. A hostname or route that belongs to another
  Worker is never taken over. Secret values are write-only: never stored,
  logged or shown.
- **Live deployment** — the production deployment of a Pages project that
  serves traffic now (Cloudflare's `canonical_deployment`). It is marked
  *Live* in the deployment list and detail; Neo Box offers neither rollback
  nor delete for it (Cloudflare refuses the delete too).
- **Deployment stages** — a Pages deployment's build stages in order
  (`queued`, `initialize`, `clone_repo`, `build`, `deploy`), each with its
  status and start / end time, read live from the deployment.
- **Build log** — a Pages deployment's build output, read live from
  Cloudflare (`.../history/logs`) and shown with the stages. It needs Pages
  Read, is never stored, and reading it is not a Resource operation (like
  an Email log). Only the last 2000 lines are returned for a long log. A
  deployment with no log reads as an empty one.
- **Build cache** — a Pages project's `build_caching` switch (read and edited
  with the other settings, logged as `update_settings`) and **Purge build
  cache** (`purge_build_cache`, always logged: clearing it is never a
  no-op). Deployments that exist are not affected.
- **Domain validation** — what Cloudflare reports about a Pages custom domain
  that is not `active` yet: the certificate validation (status, method, the
  TXT record to add, error) and the hostname verification (status, error).
  **Retry validation** (`retry_domain_validation`, a PATCH with no changes)
  asks Cloudflare to check again; an active domain is a no-op and not
  logged. Removing a domain can also delete its DNS record (`delete_dns`):
  only a CNAME from the hostname to the project's `*.pages.dev` address,
  through the DNS path (logged as a DNS operation); any other record stays,
  and a DNS problem is reported next to the removal, never undoing it.
- **Pages runtime** — one environment's (`production` / `preview`) Functions
  settings: compatibility date, compatibility flags, `fail_open`,
  `always_use_latest_compatibility_date` and Smart Placement
  (`placement_mode`: `smart`, or empty for the default placement), plus the
  read-only `usage_model`. The editable ones can be changed together
  (`update_runtime_config`, a read-modify-write under the project's lock that
  sends only these keys, so variables and bindings are never sent or
  logged; unchanged values are a no-op and not logged). Cloudflare cannot
  clear the compatibility date.
- **Project metadata** — read-only facts about a Pages project shown in
  Settings: whether it uses Pages Functions, its build image's major version,
  whether Web Analytics is on (only the public beacon tag is shown; the
  token is never read into Neo Box) and whether it is **Wrangler managed**.
- **Wrangler managed** — a Pages project whose configuration comes from a
  `wrangler.toml` / `wrangler.jsonc` in its repository (Cloudflare reports a
  non-empty `wrangler_config_hash`; the hash itself is not shown). Edits made
  from Neo Box may be refused by Cloudflare or overwritten by the next
  deployment, so Settings, Runtime and Variables say so.
- **Prune deployments** — deletes old deployments of a Pages project in bulk
  (`prune_deployments`, one summary operation per run). The filters are the
  environment (both by default in the API; the dashboard starts with
  Preview), "only failed, canceled or skipped builds", **keep the newest N**
  of each environment (whatever their state) and **delete at most M** (20 by
  default, 50 at most; the oldest first). The **live deployment** and any
  running build are never deleted, and Neo Box never passes `force`. Only the
  newest 125 deployments (5 pages of 25) are looked at; older ones are
  reported as *truncated*. A **dry run** lists what would be deleted from a
  live read and writes and logs nothing; a real run reads the project again
  first (a failed read refuses it), deletes one by one, reports each failure
  without stopping the rest, and does not retry an unclear answer.
- **Build triggers** — a Git-connected Pages project's auto-build policy,
  read from `source.config`: `deployments_enabled` (off = builds paused),
  `production_deployments_enabled`, `preview_deployment_setting` (`all` /
  `none` / `custom`) with `preview_branch_includes` / `_excludes`,
  `pr_comments_enabled`, and `path_includes` / `_excludes`. They are edited
  together or alone (`update_git_build_config`, a read-modify-write under the
  project's lock that sends the whole `source.config` back so unknown keys
  survive). The repository and `production_branch` are never changed, and a
  Direct Upload project has no build triggers (the change is refused with a
  precondition error).
- **Trigger deployment** — builds a Git project from a branch's latest commit
  (`trigger_deployment`, a POST with only the `branch`; the production branch
  when none is given). Cloudflare pulls the commit; Neo Box uploads nothing,
  and a Direct Upload project is refused before anything is sent or logged.
- **Variable import / sync** — **Import** writes a parsed `.env` (each variable
  plain text or secret, at most 100, names and the 5 KB value limit checked
  first) into one environment in one write (`set_env_vars`). **Sync** copies
  the plain text variables of one environment to the other
  (`sync_env_vars`): missing ones are added, different ones overwritten,
  secrets of the source are skipped (their values are unreadable) and a
  secret of the target is never replaced. A dry run reports the plan from a
  live read and writes nothing. The operation log keeps variable names,
  types and counts, never a value.
- **Pages bindings** — an environment's Functions bindings (KV, D1, R2,
  Durable Objects, Services, Queues, AI, Hyperdrive, Vectorize, Analytics
  Engine, mTLS, Browser), shown read-only by name and kind. Their settings
  (IDs, targets) are dropped as soon as the project is read and never
  returned or logged.
- **Email Routing** — a Zone's inbound mail routing at Cloudflare, read live.
  Neo Box can *enable* it (Cloudflare adds and locks the MX and SPF records,
  which sends the Zone's mail to Cloudflare) but never disables it.
- **Destination address** — an address of the Connection's account that mail
  can be forwarded to. It belongs to the account, not to a Zone, and is
  *verified* once its owner follows the link Cloudflare mails. A forward needs
  a verified one. Deleting one is refused while a rule or the catch-all of the
  Zone being managed still forwards to it; other Zones' rules are not checked.
- **Routing rule** — a Zone's rule that matches mail to one custom address and
  forwards it to a destination address or drops it. It can be switched on and
  off. A rule that sends to a Worker, or is owned by a Worker's wrangler
  configuration, is shown but not changed.
- **Catch-all** — the Zone's rule for mail no routing rule matches: off, drop,
  or forward. Switching it off keeps its action.
- **Email Routing operation** — a change to Email Routing started from Neo Box
  (enable, rule, catch-all, destination address), logged like a Worker or
  Pages change before it is sent, as an `email_routing` resource operation
  (Resource: the Zone's name, or "destination addresses").
- **Resource operation** — one change to a Worker or Pages project made from
  Neo Box, logged like a DNS operation (pending before it is sent, then
  succeeded, failed or unknown; a change already in effect is not logged).
  It names the resource, action and target, with the state before and after
  and what was requested, never a secret value. Email Routing changes are
  logged the same way as an **Email Routing operation**.
- **Email log** — one Email Routing event of a Zone, as Cloudflare's GraphQL
  Analytics API reports it (`emailRoutingAdaptive`): when, sender, recipient,
  subject, Cloudflare's outcome (forwarded, dropped, rejected, failed…), the
  rule that matched, and SPF / DKIM / DMARC results. One email can have
  several. Cloudflare keeps them 31 days and they need the token's Analytics
  Read permission. Neo Box reads them live, newest first, never stores them,
  and does not log reading them (unlike changes, which are Resource
  operations); message bodies are not available.
- **Zone Rules** — the five Cloudflare Zone Ruleset phases Neo Box manages:
  Single Redirects, URL Rewrite Rules, Request Header Transform Rules,
  Response Header Transform Rules and Origin Rules. Each category is read and
  changed independently, in Cloudflare's live order. Unsupported rules remain
  visible but read-only; unknown action configuration is preserved during safe
  read-modify-write operations. Zone Rules are HTTP rules and are distinct
  from DNS records, Worker routes and Email Routing rules.
- **Zone Ruleset** — Cloudflare's ordered ruleset for one Zone Rules phase.
  Neo Box reads the complete ruleset before a mutation, checks the live
  snapshot against the user's edit, logs intent before sending, and refreshes
  the affected category after a confirmed response. A successful save means
  Cloudflare accepted configuration; it does not verify traffic behavior.

### Porkbun

- **Porkbun Connection** — a Connection whose Provider is Porkbun: one Porkbun
  account reached with an API key pair (`pk1_...` / `sk1_...`, or sandbox
  `pk1_sb_...` / `sk1_sb_...`). Verified via `/ping` without changing anything;
  the secret key is stored encrypted and never returned. Neo Box only performs
  read-only queries (never edits or billable operations), so a read-only API
  key is sufficient. Credentials Porkbun no longer accepts mark the Connection
  error.
- **Porkbun Domain** — a domain in the Connection's Porkbun account, read live
  from `domain/listAll` (never stored): status, TLD, creation and expiry dates,
  auto-renew, transfer security lock, WHOIS privacy, API access opt-in,
  external nameserver flag (`notLocal`) and labels.
- **Domain details (read-only)** — a domain's authoritative nameservers, DNS
  records, URL forwarding rules, DNSSEC DS records and custom nameserver glue
  records, read live on demand per tab. Each domain must be opted into API
  access in Porkbun before these details can be read; if nameservers point
  outside `*.porkbun.com`, Neo Box flags that DNS records stored at Porkbun are
  not authoritative.

### Hetzner Cloud

- **Hetzner Cloud Connection** — a Connection whose Provider is Hetzner Cloud
  (`hetzner_cloud`): one Hetzner Cloud Project and a single project API token
  (a Read-only token is enough to connect and to read; Day-2 changes need a
  Read & Write token). Verified with `GET /servers?per_page=1`, which succeeds
  on an empty project. Resources are read live when a page opens or is
  refreshed; the only things stored besides connection metadata are the
  Hetzner Operation log, Snapshot Policies, Daily Snapshots and Inspection
  State below. A token Hetzner rejects with 401 marks the Connection error
  (also when it happens during the background Inspection); a 403 on a change
  does not (it only means the token is Read-only). Two optional, backward
  compatible settings: a **monthly budget** (EUR net, 0 = none) and
  **alerts** (on unless turned off); a Connection stored without them has no
  budget and alerts on.
- **Visible resources** — the Servers, Volumes, user-owned Snapshots and
  Backups, Firewalls, Private Networks, Load Balancers, Primary and Floating
  IPs, and SSH Keys of that project: read from Hetzner when needed, never
  persisted or synced.
- **User-owned image** — a Snapshot or Backup image in the project (Hetzner
  image types `snapshot` and `backup`). Neo Box lists and counts these only;
  Hetzner's public **system** and **app** catalog images are never shown.
  Backup storage is billed through the server's automatic-backup surcharge;
  Snapshot storage is priced separately in the cost estimate.
- **Estimated Monthly Cost** — Neo Box's EUR **net** monthly estimate from
  live resources and Hetzner's `/pricing` API: servers (by type and location),
  automatic-backup surcharge when backups are enabled, IPv4 Primary IPs,
  Volumes, Snapshots, Load Balancers, and Floating IPs. Always an estimate
  excluding VAT and traffic overage, never an invoice. When pricing or a
  billable resource list could not be loaded, the breakdown is marked
  incomplete.
- **Partial read issue** — one resource category or the pricing call that
  failed during an Overview aggregation while other categories succeeded.
  Overview still returns counts and findings from what loaded; issues name the
  source and error.
- **Finding** — a read-only condition worth reviewing on the Overview,
  computed in memory from loaded resources (not a Neo Box Alert): an unattached
  Volume, unattached Primary or Floating IP, a Server whose outgoing traffic
  exceeds 80% of its included monthly quota, or a Server that is powered off
  but still incurs monthly charges.
- **Server Metrics** — live CPU, disk and network time series for one Server
  from Hetzner's metrics API, for a chosen window (1h, 24h, 7d or 30d). Read
  on demand; not stored.
- **Day-2 operation** — a change started from Neo Box to a Hetzner resource:
  Server power (power on, shutdown, reboot, power off, reset), automatic
  backups on/off, delete/rebuild protection, rename and labels; Firewall rule
  edits and applying a Firewall to servers or label selectors; creating and
  deleting a Snapshot; attaching, detaching and growing a Volume; adding and
  deleting an SSH Key. Dangerous ones are confirmed in the UI. Never
  available: deleting a server, volume or firewall, or rebuilding a server.
- **Read-only token** — a Hetzner API token that cannot change anything. It is
  still a valid Connection: Hetzner answers every change with 403, which Neo
  Box returns as `PermissionDenied` with a hint to use a Read & Write token. It
  does not mark the Connection error and never signs the user out.
- **Hetzner Operation** — one row of the operation log
  (`hetzner_resource_operations`): resource kind and id, the name it had, the
  action, a summary of what was asked, the before and after state (never
  credentials or key material, only an SSH key fingerprint), the Hetzner action
  id, status, error, and who did it (a user, or `scheduler`). Written
  **before** the change is sent (`pending`), then finished as `succeeded`,
  `failed` or `unknown`. If the row cannot be written, nothing is sent.
  Changes that would change nothing (already powered on, same labels) are not
  sent or logged. Deleting the Connection deletes its operations, policies,
  Daily Snapshots and Inspection State.
- **Unknown (operation status)** — the change was sent but Hetzner's answer
  never came (5xx, timeout, network) or its Action had not finished within
  the wait. It is **not retried**, because it may already have happened;
  only a 429 (rate limit, nothing happened) is retried. The user is told to
  refresh and check.
- **Snapshot Policy** — a Server's schedule for automatic Snapshots
  (`hetzner_snapshot_policies`, one per Connection and Server): cron
  expression (at most one run an hour, optional `CRON_TZ=`), how many
  snapshots to keep, a description prefix, enabled flag, and the last run's
  time, status and error. Runs inside the Neo Box process. Its snapshots carry
  the labels `neobox/scheduled-snapshot` and `neobox/server-id`; retention
  deletes only snapshots with both labels for that server, so **manual
  snapshots are never deleted**, and users cannot set `neobox/` labels. A
  failed run records `last_status = failed` and sends an Alert.
- **Inspection** — the background job (`hetzneracct.Manager.InspectAll`, hourly
  at minute 17 UTC and once at start-up) that reads each Hetzner Connection
  (servers, volumes, user-owned images, load balancers, primary and floating
  IPs, pricing: 7 list calls, behind the Connection's rate limiter), stores
  the day's Daily Snapshot the first time it runs on a UTC day, and raises the
  Inspection Alerts when the Connection has alerts on. With alerts off and
  today's snapshot taken it makes no request. A Connection whose health is
  `error` is skipped until it is fixed; a rejected token (401) marks the
  Connection `error`, which raises the usual connection Alert.
- **Daily Snapshot** — one row per Connection and UTC day
  (`hetzner_daily_snapshots`, unique on `connection_id + day`): resource counts
  (servers, volumes, snapshots, load balancers, primary and floating IPs), the
  Estimated Monthly Cost in EUR net with its breakdown, and the month-to-date
  outgoing traffic of all servers. Taken by the Inspection, or on demand
  (`SyncHetznerDailySnapshot`, which replaces today's row). A read that failed
  in part stores **nothing**: a snapshot with missing resources would show as
  a drop in the trend. The Overview charts the last 30 or 90 days.
- **Inspection State** — what the Inspection remembers between runs
  (`hetzner_inspection_states`, one per Connection): each server's last
  status, each load balancer's last health, and the day each idle paid
  resource was first seen idle. The first run only records it; alerts are
  about changes.
- **Inspection Alert** — a `notify` Alert (source `hetzner`) whose dedupe key
  holds its period or resource, so delivery is once per period:
  `traffic_80` / `traffic_95` (a server's outgoing traffic reached 80% /
  95% of its included traffic; only the highest threshold passed is raised;
  key = connection, server, month, threshold), `server_down` (a server that
  was not off or unknown is now off or unknown; key = server and hour),
  `lb_unhealthy` (a load balancer has an unhealthy target and had none at the
  last run; key = load balancer and hour), `budget_exceeded` (the estimate is
  over the Connection's budget; key = month), `idle_resources` (a Volume not
  attached, IPv4 Primary IP or Floating IP not assigned for at least 3 days;
  key = ISO week). A list that could not be read neither alerts nor resets
  its state.

### Google Workspace

- **Workspace Connection** — one Service Account owned by a Neo Box User,
  reusable across several independent Workspace Tenants.
- **Workspace Tenant** — one independent Google Workspace organization,
  identified by its Customer ID, that authorizes a Workspace Connection.
  Multiple domains within the same organization belong to the same Tenant.
- **Delegated administrator** — the administrator in a Workspace Tenant
  whose authority the Service Account uses to manage that Tenant's users.
- **Workspace User** — a Google user account within one Workspace Tenant;
  distinct from a User who signs in to Neo Box.

- **Workspace alias** — an additional email address for a Workspace User.
  An alias generated by Google from a domain alias is managed by Google.
- **Workspace Group** — a tenant-owned group with an email address and members;
  members may be users or groups, including external addresses.
- **Group membership** — a direct relationship between a Workspace Group and
  a member, with the role Member, Manager or Owner.
- **Organization unit (OU)** — a node in a Workspace Tenant's organization
  hierarchy. Users belong to an OU and may inherit its Google policies.
- **Application grant** — a Workspace User's authorization for an application
  to access specified Google scopes. Revoking it removes existing grants,
  but does not permanently prohibit future authorization.

- **Workspace operation** — a change initiated from Neo Box, with its actor,
  tenant, requested change and confirmed or unconfirmed result. It does not
  include changes made directly in Google's admin console.
- **Google audit activity** — an event reported by Google for a Workspace
  Tenant, such as a login or an administrator action.
- **Security finding** — an account condition worth reviewing, such as an
  administrator without two-step verification or an inactive account. Missing
  account data is unknown, not evidence that a protection is disabled.

- **Gmail settings** — a Workspace User's own mailbox configuration (vacation
  responder, forwarding, delegates, filters, send-as), never messages. Read
  and changed by impersonating that user; see ADR 0008.
- **Access reason** — the text an administrator gives before Neo Box touches a
  Workspace User's Gmail settings or mail, stored with each operation it covers.
  It is accountability, not authorization.
- **Gmail mail** — a Workspace User's labels, messages and attachments, read
  live (never stored) by impersonating that user with `gmail.readonly`; see
  ADR 0010. Neo Box only reads: it does not change a message's read state or
  labels, and does not send. Opening a message does not mark it read.
- **Mail access** — one search, message open, label list or attachment download,
  each its own Workspace operation. It records the message ID, counts and
  query operator names, never subjects, bodies, addresses, file names or query
  values.

### Notifications

- **Notification channel** — one place a User's alerts are delivered; today a
  Telegram chat reached through the User's own bot. Its secret (the bot
  token) is sealed like a Connection's credentials and never returned. A
  channel can be turned off without deleting it.
- **Alert** — something background work wants a User to know: a failed
  scheduled Snapshot, a failed Restore, a Connection whose health turned to
  error, or a Wasabi Connection that is over or on track to go over its
  Budget, downloading more than it stores, or deleting a large share of its
  data in a day. Each Alert has a dedupe key chosen by whatever raised it, so a
  problem is reported once however often it is seen. Alerts go to every
  enabled channel of the User and are kept as a log with their delivery
  outcome.

### Telegram Bot

- **Telegram binding** — a 1-to-1 link between one Neo Box User and one
  Telegram private chat for the server-wide Telegram bot, created via a
  short-lived single-use deep link from **Settings → Telegram Bot** (only the
  link token's sha256 is stored). Group chats are ignored, disabled Users are
  refused, and the bot only reads Connection status and non-secret settings;
  it never decrypts credentials or mutates Connections. See ADR 0014.

## Planned (not yet modeled)

- More **Providers** beyond those listed above.
