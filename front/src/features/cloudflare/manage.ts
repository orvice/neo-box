import type { JsonObject } from '@bufbuild/protobuf'
import {
  CloudflarePagesEnvironment as Env,
  CloudflareTunnelRecordStatus as RecordStatus,
  type CloudflarePagesBinding,
  type CloudflarePagesDeployment,
  type CloudflarePagesDomain,
  type CloudflarePagesGitBuildConfig,
  type CloudflarePagesLogLine,
  type CloudflarePagesProject,
  type CloudflarePagesRuntime,
  type CloudflarePagesStage,
  type CloudflareResourceOperation,
  type CloudflareTunnelRecordResult,
  type CloudflareWorkerDeployment,
  type GetCloudflarePagesProjectResponse,
  type PruneCloudflarePagesDeploymentsResponse,
} from '@/api/cloudflare'

// Light checks that save a round trip; the backend and Cloudflare check
// again and have the last word.

const LABEL = /^[a-z0-9_]([a-z0-9_-]*[a-z0-9_])?$/
const CRON_FIELD = /^[0-9A-Za-z*/,\-?#]+$/
const BINDING = /^[A-Za-z_][A-Za-z0-9_]*$/
const PROJECT = /^[a-z0-9][a-z0-9-]*$/
const BRANCH = /^[A-Za-z0-9._/-]+$/
const MAX_SECRET_BYTES = 5 * 1024
const COMPAT_DATE = /^\d{4}-\d{2}-\d{2}$/
const COMPAT_FLAG = /^[a-z][a-z0-9_]*$/

/** The problem with a custom domain, or undefined when it looks right. */
export function domainProblem(input: string): string | undefined {
  const h = input.trim().toLowerCase()
  if (!h) return 'Enter the hostname.'
  if (h.includes('*')) return 'A wildcard cannot be a custom domain.'
  const labels = h.split('.')
  if (labels.length < 2 || !labels.every((l) => LABEL.test(l)))
    return 'Use a domain name such as app.example.com, without a scheme, port or path.'
}

/** The problem with a Worker route pattern, or undefined. */
export function routeProblem(input: string): string | undefined {
  const p = input.trim()
  if (!p) return 'Enter the route pattern.'
  if (p.length > 1000 || /\s/.test(p))
    return 'A route pattern such as example.com/* has no spaces.'
  if (p.includes('://'))
    return 'Leave out the scheme: example.com/*, not https://example.com/*.'
  const host = p.split('/')[0]
  if (!p.includes('/')) return `Add a path, e.g. ${host}/*.`
  if (host.includes(':')) return 'Leave out the port.'
  const zoneHost = host.replace(/^[*.]+/, '')
  if (!zoneHost || !zoneHost.includes('.') || zoneHost.includes('*'))
    return 'Start with a domain name of a zone, optionally with a leading wildcard, e.g. *.example.com/*.'
}

/** The problem with a cron trigger, or undefined. */
export function cronProblem(input: string): string | undefined {
  const fields = input.trim().split(/\s+/).filter(Boolean)
  if (fields.length !== 5)
    return 'A cron trigger has five fields, e.g. */15 * * * *.'
  const bad = fields.find((f) => !CRON_FIELD.test(f))
  if (bad) return `"${bad}" is not a valid cron field.`
}

/** The problem with a secret or variable name, or undefined. */
export function bindingNameProblem(input: string): string | undefined {
  const n = input.trim()
  if (!n) return 'Enter a name.'
  if (n.length > 255 || !BINDING.test(n))
    return 'Use letters, digits and underscores, and do not start with a digit.'
}

/** The problem with a secret's value, or undefined. */
export function secretValueProblem(value: string): string | undefined {
  if (!value) return 'Enter the value.'
  if (new TextEncoder().encode(value).length > MAX_SECRET_BYTES)
    return 'A value is at most 5 KB.'
}

/** The problem with a new Pages project's name, or undefined. */
export function projectNameProblem(input: string): string | undefined {
  const n = input.trim()
  if (!n) return 'Enter a name.'
  if (n.length > 58 || !PROJECT.test(n))
    return 'Use at most 58 lowercase letters, digits and hyphens, starting with a letter or digit.'
}

/** The problem with a production branch name, or undefined. */
export function branchProblem(input: string): string | undefined {
  const b = input.trim()
  if (!b) return 'Enter the branch.'
  if (b.length > 255 || !BRANCH.test(b)) return 'That is not a Git branch name.'
}

/** What a typed-name confirmation needs to match. */
export function nameConfirmed(typed: string, name: string): boolean {
  return typed.trim() === name
}

/** The public address a Worker answers on at workers.dev. */
export function workersDevUrl(name: string, subdomain: string) {
  return subdomain ? `https://${name}.${subdomain}.workers.dev` : undefined
}

/** How much of the traffic each version of the live deployment gets. */
export function servedVersions(
  deployments: CloudflareWorkerDeployment[]
): Map<string, number> {
  // Cloudflare lists the newest deployment first.
  const live = deployments[0]
  return new Map((live?.versions ?? []).map((v) => [v.versionId, v.percentage]))
}

/**
 * Whether a version can be rolled back to: any that is not already taking
 * all the traffic.
 */
export function canRollbackTo(
  versionId: string,
  served: Map<string, number>
): boolean {
  return served.get(versionId) !== 100
}

/**
 * How a build stands from its last stage and that stage's status, with the
 * classes that colour its badge. Works for a deployment and for the summary
 * the project list carries.
 */
export function stageBadge(
  stage: string,
  stageStatus: string,
  isSkipped = false
): { label: string; className: string } {
  if (isSkipped)
    return { label: 'Skipped', className: 'bg-muted text-muted-foreground' }
  if (stageStatus === 'success') {
    return stage === 'deploy'
      ? {
          label: 'Success',
          className: 'bg-success-muted text-success-foreground',
        }
      : {
          label: `Success · ${stage}`,
          className: 'bg-success-muted text-success-foreground',
        }
  }
  if (stageStatus === 'failure' || stageStatus === 'failed')
    return {
      label: `Failed · ${stage}`,
      className: 'bg-danger-muted text-danger-foreground',
    }
  if (stageStatus === 'canceled')
    return { label: 'Canceled', className: 'bg-muted text-muted-foreground' }
  return {
    label: stage ? `${stage} · ${stageStatus || 'pending'}` : 'Pending',
    className: 'bg-warning-muted text-warning-foreground',
  }
}

/** How a Pages deployment stands, with the classes that colour its badge. */
export function deploymentStatus(d: CloudflarePagesDeployment): {
  label: string
  className: string
} {
  return stageBadge(d.stage, d.stageStatus, d.isSkipped)
}

/** Whether a deployment finished and went live. */
export function deploymentSucceeded(d: CloudflarePagesDeployment): boolean {
  return d.stage === 'deploy' && d.stageStatus === 'success'
}

/** The environment's name as the page shows it. */
export function environmentLabel(e: Env): string {
  return e === Env.PREVIEW ? 'Preview' : 'Production'
}

/** The Pages project's address at pages.dev. */
export function pagesDevUrl(subdomain: string) {
  return subdomain ? `https://${subdomain}` : undefined
}

const actionLabels: Record<string, string> = {
  set_workers_dev: 'workers.dev',
  attach_domain: 'Attached domain',
  detach_domain: 'Detached domain',
  add_route: 'Added route',
  delete_route: 'Deleted route',
  add_schedule: 'Added cron trigger',
  delete_schedule: 'Deleted cron trigger',
  put_secret: 'Set secret',
  delete_secret: 'Deleted secret',
  rollback: 'Rolled back to version',
  delete: 'Deleted Worker',
  create_project: 'Created project',
  update_settings: 'Changed settings',
  delete_project: 'Deleted project',
  retry_deployment: 'Retried deployment',
  rollback_deployment: 'Rolled back to deployment',
  delete_deployment: 'Deleted deployment',
  add_domain: 'Added domain',
  delete_domain: 'Deleted domain',
  set_env_var: 'Set variable',
  delete_env_var: 'Deleted variable',
  enable_routing: 'Enabled Email Routing',
  create_rule: 'Added routing rule',
  update_rule: 'Changed routing rule',
  enable_rule: 'Enabled routing rule',
  disable_rule: 'Disabled routing rule',
  delete_rule: 'Deleted routing rule',
  set_catch_all: 'Changed catch-all',
  create_address: 'Added destination address',
  delete_address: 'Deleted destination address',
  create_http_rule: 'Added HTTP rule',
  update_http_rule: 'Changed HTTP rule',
  enable_http_rule: 'Enabled HTTP rule',
  disable_http_rule: 'Disabled HTTP rule',
  delete_http_rule: 'Deleted HTTP rule',
  reorder_http_rules: 'Reordered HTTP rules',
  purge_build_cache: 'Purged build cache',
  retry_domain_validation: 'Retried domain validation',
  update_runtime_config: 'Changed runtime settings',
  update_git_build_config: 'Changed build triggers',
  trigger_deployment: 'Triggered deployment',
  set_env_vars: 'Imported variables',
  sync_env_vars: 'Synced variables',
  prune_deployments: 'Pruned deployments',
}

/** Words for a logged change's action; an unknown action is shown as is. */
export function actionLabel(op: Pick<CloudflareResourceOperation, 'action'>) {
  return actionLabels[op.action] ?? op.action.replace(/_/g, ' ')
}

/**
 * The part of a logged change that says what it did, e.g. "enabled" for a
 * workers.dev change, from what was confirmed or else what was asked for.
 */
export function actionDetail(
  op: Pick<CloudflareResourceOperation, 'action' | 'after' | 'requested'>
): string {
  if (op.action === 'set_workers_dev') {
    const state = (op.after ?? op.requested)?.enabled
    return state === undefined ? '' : state ? 'enabled' : 'disabled'
  }
  return ''
}

/** A logged state, flattened to short key: value text. */
export function stateSummary(state: JsonObject | undefined): string {
  if (!state) return ''
  return Object.entries(state)
    .map(([k, v]) => `${k.replace(/_/g, ' ')}: ${stateValue(v)}`)
    .join(' · ')
}

function stateValue(v: unknown): string {
  if (v === null || v === undefined || v === '') return '-'
  if (Array.isArray(v)) return v.length ? v.map(stateValue).join(', ') : 'none'
  if (typeof v === 'object')
    return Object.entries(v as JsonObject)
      .map(([k, x]) => `${k}=${stateValue(x)}`)
      .join(', ')
  return String(v)
}

/** How the DNS part of adding a Pages domain went, for a message. */
export function pagesRecordOutcome(
  r: CloudflareTunnelRecordResult | undefined
): {
  tone: 'success' | 'warning' | 'none'
  message: string
} {
  if (!r) return { tone: 'none', message: '' }
  switch (r.status) {
    case RecordStatus.CREATED:
      return {
        tone: 'success',
        message: 'A proxied CNAME to the project was created.',
      }
    case RecordStatus.EXISTS:
      return {
        tone: 'success',
        message: r.message || 'DNS already points at the project.',
      }
    case RecordStatus.DELETED:
      return {
        tone: 'success',
        message: 'The CNAME to the project was deleted.',
      }
    case RecordStatus.KEPT:
    case RecordStatus.NO_ZONE:
    case RecordStatus.CONFLICT:
    case RecordStatus.FAILED:
      return { tone: 'warning', message: r.message || 'DNS was not changed.' }
  }
  return { tone: 'none', message: '' }
}

/** What to tell the user once a change request succeeded. */
export function changeOutcome(
  title: string,
  res: { changed: boolean; operationLogError: string }
): { kind: 'success' | 'info'; title: string; warning?: string } {
  const warning = res.operationLogError || undefined
  return res.changed
    ? { kind: 'success', title, warning }
    : { kind: 'info', title: 'Already as requested; nothing changed', warning }
}

// --- Pages: deployment stages and build logs ---

const stageNames: Record<string, string> = {
  queued: 'Queued',
  initialize: 'Initialize',
  clone_repo: 'Clone repository',
  build: 'Build',
  deploy: 'Deploy',
}

/** The words for a build stage's name; an unknown stage is shown as is. */
export function stageLabel(name: string): string {
  return stageNames[name] ?? name.replace(/_/g, ' ')
}

/** How a build stage stands, with the classes that colour its badge. */
export function stageStatus(s: Pick<CloudflarePagesStage, 'status'>): {
  label: string
  className: string
} {
  switch (s.status) {
    case 'success':
      return {
        label: 'Success',
        className: 'bg-success-muted text-success-foreground',
      }
    case 'failure':
    case 'failed':
      return {
        label: 'Failed',
        className: 'bg-danger-muted text-danger-foreground',
      }
    case 'active':
      return {
        label: 'Running',
        className: 'bg-warning-muted text-warning-foreground',
      }
    case 'canceled':
      return { label: 'Canceled', className: 'bg-muted text-muted-foreground' }
    case 'skipped':
      return { label: 'Skipped', className: 'bg-muted text-muted-foreground' }
    case 'idle':
    case '':
      return {
        label: 'Not started',
        className: 'bg-muted text-muted-foreground',
      }
  }
  return { label: s.status, className: 'bg-muted text-muted-foreground' }
}

/** How long a stage took, e.g. "12s" or "1m 05s"; "-" when it has not ended. */
export function stageDuration(
  s: Pick<CloudflarePagesStage, 'startedAt' | 'endedAt'>
): string {
  if (!s.startedAt || !s.endedAt) return '-'
  const ms =
    Number(s.endedAt.seconds - s.startedAt.seconds) * 1000 +
    (s.endedAt.nanos - s.startedAt.nanos) / 1e6
  if (ms < 0) return '-'
  if (ms < 1000) return `${Math.round(ms)}ms`
  const total = Math.round(ms / 1000)
  if (total < 60) return `${total}s`
  const m = Math.floor(total / 60)
  return `${m}m ${String(total % 60).padStart(2, '0')}s`
}

/** The stage that failed, if any: where to look in the build log. */
export function failedStage(
  stages: CloudflarePagesStage[]
): CloudflarePagesStage | undefined {
  return stages.find((s) => s.status === 'failure' || s.status === 'failed')
}

/** A build log as plain text, one line each, with its timestamp when known. */
export function buildLogText(
  lines: Pick<CloudflarePagesLogLine, 'text' | 'time'>[]
): string {
  return lines
    .map((l) => {
      const t = l.time
        ? new Date(Number(l.time.seconds) * 1000 + l.time.nanos / 1e6)
            .toISOString()
            .slice(11, 23)
        : ''
      return t ? `${t}  ${l.text}` : l.text
    })
    .join('\n')
}

// --- Pages: custom domain diagnostics ---

/** Whether a custom domain can be asked to validate again. */
export function canRetryDomainValidation(
  d: Pick<CloudflarePagesDomain, 'status'>
): boolean {
  return d.status !== 'active'
}

/** How a custom domain stands, with the classes that colour its badge. */
export function domainStatus(d: Pick<CloudflarePagesDomain, 'status'>): {
  label: string
  className: string
} {
  if (d.status === 'active')
    return {
      label: 'active',
      className: 'bg-success-muted text-success-foreground',
    }
  if (
    d.status === 'error' ||
    d.status === 'blocked' ||
    d.status === 'deactivated'
  )
    return {
      label: d.status,
      className: 'bg-danger-muted text-danger-foreground',
    }
  return {
    label: d.status || 'unknown',
    className: 'bg-warning-muted text-warning-foreground',
  }
}

/**
 * What to tell the user about a domain that is not active yet: Cloudflare's
 * reasons, and the TXT record to add when the validation method needs one.
 * Nothing for an active domain.
 */
export function domainDiagnosis(d: CloudflarePagesDomain): {
  lines: string[]
  txt?: { name: string; value: string }
} {
  if (d.status === 'active') return { lines: [] }
  const lines: string[] = []
  const v = d.validation
  const ver = d.verification
  if (ver?.errorMessage) lines.push(`Verification: ${ver.errorMessage}`)
  else if (ver?.status && ver.status !== 'active')
    lines.push(`Verification ${ver.status}`)
  if (v?.errorMessage) lines.push(`Certificate: ${v.errorMessage}`)
  else if (v?.status && v.status !== 'active')
    lines.push(
      `Certificate validation ${v.status}${v.method ? ` (${v.method})` : ''}`
    )
  const out: { lines: string[]; txt?: { name: string; value: string } } = {
    lines,
  }
  if (v?.txtName && v.txtValue) out.txt = { name: v.txtName, value: v.txtValue }
  return out
}

// --- Pages: runtime and Functions bindings ---

const bindingLabels: Record<string, string> = {
  kv_namespace: 'KV namespace',
  d1: 'D1 database',
  r2_bucket: 'R2 bucket',
  durable_object: 'Durable Object',
  service: 'Service',
  queue: 'Queue',
  ai: 'Workers AI',
  hyperdrive: 'Hyperdrive',
  vectorize: 'Vectorize index',
  analytics_engine: 'Analytics Engine',
  mtls_certificate: 'mTLS certificate',
  browser: 'Browser',
}

/** The words for a Functions binding's kind. */
export function bindingTypeLabel(type: string): string {
  return bindingLabels[type] ?? type.replace(/_/g, ' ')
}

/** Bindings grouped by kind, in the order Cloudflare lists them. */
export function groupBindings(
  bindings: CloudflarePagesBinding[]
): { type: string; label: string; names: string[] }[] {
  const groups = new Map<string, string[]>()
  for (const b of bindings) {
    groups.set(b.type, [...(groups.get(b.type) ?? []), b.name])
  }
  return [...groups].map(([type, names]) => ({
    type,
    label: bindingTypeLabel(type),
    names,
  }))
}

/** The problem with a compatibility date, or undefined; empty is allowed. */
export function compatibilityDateProblem(input: string): string | undefined {
  const d = input.trim()
  if (!d) return undefined
  if (!COMPAT_DATE.test(d)) return 'Use a date like 2026-01-31.'
  const t = new Date(`${d}T00:00:00Z`)
  if (Number.isNaN(t.getTime()) || t.toISOString().slice(0, 10) !== d)
    return 'That is not a calendar date.'
}

/** Compatibility flags typed separated by commas, spaces or lines. */
export function parseFlags(input: string): string[] {
  const out: string[] = []
  for (const f of input.split(/[\s,]+/)) {
    if (f && !out.includes(f)) out.push(f)
  }
  return out
}

/** The problem with typed compatibility flags, or undefined. */
export function compatibilityFlagsProblem(input: string): string | undefined {
  const flags = parseFlags(input)
  const bad = flags.find((f) => f.length > 100 || !COMPAT_FLAG.test(f))
  if (bad)
    return `"${bad}" is not a flag: use lowercase letters, digits and underscores.`
  if (flags.length > 64) return 'At most 64 flags.'
}

/** Whether two flag lists hold the same flags in the same order. */
export function sameFlags(a: readonly string[], b: readonly string[]) {
  return a.length === b.length && a.every((f, i) => f === b[i])
}

// --- Pages: Git build policy ---

const PREVIEW_SETTINGS: Record<string, string> = {
  all: 'All branches',
  none: 'None',
  custom: 'Custom branches',
}

/** The words for a preview deployment setting. */
export function previewSettingLabel(setting: string): string {
  return PREVIEW_SETTINGS[setting] ?? (setting || 'Cloudflare default')
}

/** Patterns typed one per line or separated by commas; blanks and repeats go. */
export function parsePatterns(input: string): string[] {
  const out: string[] = []
  for (const p of input.split(/[\n,]+/)) {
    const t = p.trim()
    if (t && !out.includes(t)) out.push(t)
  }
  return out
}

/** The problem with typed branch or path patterns, or undefined. */
export function patternsProblem(input: string): string | undefined {
  const patterns = parsePatterns(input)
  const bad = patterns.find((p) => p.length > 255 || /\s/.test(p))
  if (bad)
    return `"${bad}" is not a pattern: at most 255 characters, no spaces.`
  if (patterns.length > 100) return 'At most 100 patterns.'
}

/** Whether two lists hold the same items in the same order. */
export function sameList(a: readonly string[], b: readonly string[]) {
  return a.length === b.length && a.every((x, i) => x === b[i])
}

/** Whether automatic builds are paused for the project. */
export function buildsPaused(g: CloudflarePagesGitBuildConfig | undefined) {
  return g?.deploymentsEnabled === false
}

/** What an optional switch reads as: unset means Cloudflare's own default. */
export function switchLabel(v: boolean | undefined): string {
  return v === undefined ? 'Cloudflare default' : v ? 'On' : 'Off'
}

// --- Pages: project list ---

/** Where a project in the list builds from: its repository or an upload. */
export function projectSource(
  p: Pick<CloudflarePagesProject, 'sourceType' | 'gitRepository'>
): string {
  if (p.sourceType === 'direct_upload') return 'Direct upload'
  return p.gitRepository ? p.gitRepository : 'Git'
}

/** The latest production deployment's badge, or undefined when it has none. */
export function latestProductionBadge(
  p: Pick<CloudflarePagesProject, 'latestProductionDeployment'>
): { label: string; className: string } | undefined {
  const d = p.latestProductionDeployment
  if (!d) return undefined
  return stageBadge(d.stage, d.status)
}

// --- Pages: .env import ---

export type DotenvEntry = { name: string; value: string; line: number }
export type DotenvProblem = { line: number; message: string }

/** Why a variable's value cannot be imported, or undefined. */
function dotenvValueProblem(value: string): string | undefined {
  if (!value) return 'the value is empty'
  if (new TextEncoder().encode(value).length > MAX_SECRET_BYTES)
    return 'the value is over 5 KB'
}

/** Reads a quoted value starting at the opening quote; undefined if unclosed. */
function quoted(rest: string): string | undefined {
  const q = rest[0]
  let out = ''
  for (let i = 1; i < rest.length; i++) {
    const c = rest[i]
    if (q === '"' && c === '\\' && i + 1 < rest.length) {
      const n = rest[++i]
      out += n === 'n' ? '\n' : n === 'r' ? '\r' : n === 't' ? '\t' : n
    } else if (c === q) {
      const tail = rest.slice(i + 1).trim()
      return tail === '' || tail.startsWith('#') ? out : undefined
    } else out += c
  }
  return undefined
}

/**
 * Parses .env text: KEY=value lines, optional `export`, # comments, single or
 * double quotes (double quotes understand \n), and inline comments after an
 * unquoted value. When a name repeats the last one wins. Lines that cannot be
 * imported are reported with their line number and never include a value.
 */
export function parseDotenv(text: string): {
  entries: DotenvEntry[]
  problems: DotenvProblem[]
} {
  const byName = new Map<string, DotenvEntry>()
  const problems: DotenvProblem[] = []
  text.split(/\r?\n/).forEach((raw, i) => {
    const line = i + 1
    let t = raw.trim()
    if (!t || t.startsWith('#')) return
    if (/^export\s+/.test(t)) t = t.replace(/^export\s+/, '')
    const eq = t.indexOf('=')
    if (eq < 0) {
      problems.push({ line, message: 'expected NAME=value' })
      return
    }
    const name = t.slice(0, eq).trim()
    const bad = bindingNameProblem(name)
    if (bad) {
      problems.push({ line, message: `${name || 'the name'}: ${bad}` })
      return
    }
    const rest = t.slice(eq + 1).trim()
    let value: string | undefined
    if (rest.startsWith('"') || rest.startsWith("'")) {
      value = quoted(rest)
      if (value === undefined) {
        problems.push({ line, message: `${name}: unterminated quote` })
        return
      }
    } else {
      value = rest.replace(/\s+#.*$/, '').trim()
    }
    const vp = dotenvValueProblem(value)
    if (vp) {
      problems.push({ line, message: `${name}: ${vp}` })
      return
    }
    byName.delete(name)
    byName.set(name, { name, value, line })
  })
  return { entries: [...byName.values()], problems }
}

/** At most this many variables go in one import. */
export const MAX_IMPORT_VARIABLES = 100

// --- Pages: syncing variables between environments ---

/** One line saying what a sync will do, from the backend's plan. */
export function syncSummary(plan: {
  addedNames: string[]
  overwrittenNames: string[]
  skippedSecretNames: string[]
}): string {
  const parts = [
    `${plan.addedNames.length} added`,
    `${plan.overwrittenNames.length} overwritten`,
  ]
  if (plan.skippedSecretNames.length)
    parts.push(`${plan.skippedSecretNames.length} secrets skipped`)
  return parts.join(' · ')
}

// --- Pages: project metadata and runtime ---

/** The notice shown where a repository Wrangler config manages the project. */
export const WRANGLER_NOTICE =
  'This project is managed by a wrangler.toml / wrangler.jsonc in its repository. Changes made here may be rejected by Cloudflare, or overwritten by the next deployment.'

/** Whether the project runs Pages Functions, for the Settings list. */
export function functionsLabel(
  p: Pick<GetCloudflarePagesProjectResponse, 'usesFunctions'>
): string {
  return p.usesFunctions ? 'Enabled' : 'Not used'
}

/** The build image's version, e.g. "v3"; Cloudflare's default when unsaid. */
export function buildImageLabel(
  p: Pick<GetCloudflarePagesProjectResponse, 'buildImageMajorVersion'>
): string {
  return p.buildImageMajorVersion > 0
    ? `v${p.buildImageMajorVersion}`
    : 'Cloudflare default'
}

/** Whether Web Analytics is on; only the public beacon tag is ever shown. */
export function webAnalyticsLabel(
  p: Pick<
    GetCloudflarePagesProjectResponse,
    'webAnalyticsEnabled' | 'webAnalyticsTag'
  >
): string {
  if (!p.webAnalyticsEnabled) return 'Off'
  return p.webAnalyticsTag ? `On · ${p.webAnalyticsTag}` : 'On'
}

/** Where the project's configuration comes from. */
export function wranglerLabel(
  p: Pick<GetCloudflarePagesProjectResponse, 'wranglerManaged'>
): string {
  return p.wranglerManaged
    ? 'Managed by a Wrangler config in the repository'
    : 'Not managed by Wrangler'
}

/** The words for a Functions placement mode: "smart" or the default. */
export function placementLabel(mode: string): string {
  return mode === 'smart' ? 'Smart Placement' : 'Default placement'
}

const USAGE_MODELS: Record<string, string> = {
  standard: 'Standard',
  bundled: 'Bundled (legacy)',
  unbound: 'Unbound (legacy)',
}

/** The words for a Functions usage model; unknown models are shown as is. */
export function usageModelLabel(model: string): string {
  return USAGE_MODELS[model] ?? (model || 'Cloudflare default')
}

/** What the placement toggle sends: "smart" to turn it on, "off" to turn it off. */
export function placementModeFor(smart: boolean): string {
  return smart ? 'smart' : 'off'
}

/** The runtime change the edit dialog's switches ask for; undefined for no change. */
export function runtimeSwitchPatch(
  runtime: Pick<
    CloudflarePagesRuntime,
    'alwaysUseLatestCompatibilityDate' | 'placementMode'
  >,
  next: { alwaysLatest: boolean; smartPlacement: boolean }
): { alwaysUseLatestCompatibilityDate?: boolean; placementMode?: string } {
  const patch: {
    alwaysUseLatestCompatibilityDate?: boolean
    placementMode?: string
  } = {}
  if (next.alwaysLatest !== (runtime.alwaysUseLatestCompatibilityDate ?? false))
    patch.alwaysUseLatestCompatibilityDate = next.alwaysLatest
  if (next.smartPlacement !== (runtime.placementMode === 'smart'))
    patch.placementMode = placementModeFor(next.smartPlacement)
  return patch
}

// --- Pages: pruning deployments ---

export const PRUNE_DEFAULT_KEEP = 5
export const PRUNE_DEFAULT_MAX = 20
export const PRUNE_MAX = 50

/** A whole number typed in a field, or undefined when it is not one. */
export function parseCount(input: string): number | undefined {
  const t = input.trim()
  return /^\d{1,6}$/.test(t) ? Number(t) : undefined
}

/** The problem with the "keep the newest N" field, or undefined. */
export function pruneKeepProblem(input: string): string | undefined {
  if (parseCount(input) === undefined) return 'Enter a whole number, 0 or more.'
}

/** The problem with the "delete at most N" field, or undefined. */
export function pruneMaxProblem(input: string): string | undefined {
  const n = parseCount(input)
  if (n === undefined || n < 1 || n > PRUNE_MAX)
    return `Enter a number from 1 to ${PRUNE_MAX}.`
}

type PruneCounts = Pick<
  PruneCloudflarePagesDeploymentsResponse,
  | 'candidates'
  | 'scannedCount'
  | 'truncated'
  | 'skippedLiveCount'
  | 'skippedKeptCount'
  | 'skippedInProgressCount'
  | 'skippedNotMatchingCount'
  | 'skippedOverLimitCount'
>

/** Why deployments are left out of a prune; the live one is always listed. */
export function pruneSkipNotes(r: PruneCounts): string[] {
  const notes: string[] = []
  const n = (count: number, one: string, many = one) =>
    `${count} ${count === 1 ? one : many}`
  if (r.skippedLiveCount > 0)
    notes.push(
      `${n(
        r.skippedLiveCount,
        'live production deployment',
        'live production deployments'
      )} protected`
    )
  if (r.skippedKeptCount > 0)
    notes.push(
      `${n(r.skippedKeptCount, 'newest deployment', 'newest deployments')} kept`
    )
  if (r.skippedInProgressCount > 0)
    notes.push(
      `${n(r.skippedInProgressCount, 'running build', 'running builds')} skipped`
    )
  if (r.skippedNotMatchingCount > 0)
    notes.push(
      `${r.skippedNotMatchingCount} not failed, canceled or skipped (left alone)`
    )
  if (r.skippedOverLimitCount > 0)
    notes.push(
      `${r.skippedOverLimitCount} more over the limit (the oldest go first; prune again for the rest)`
    )
  return notes
}

/** One line about what was looked at. */
export function pruneScanSummary(r: PruneCounts): string {
  const looked = `Looked at the newest ${r.scannedCount} deployment${r.scannedCount === 1 ? '' : 's'}`
  return r.truncated
    ? `${looked}; older ones were not checked. Prune again after this to reach them.`
    : `${looked}.`
}

/** What to say once a prune ran: how many were deleted and which failed. */
export function pruneOutcome(
  r: Pick<
    PruneCloudflarePagesDeploymentsResponse,
    'deletedIds' | 'failures' | 'applied'
  >
): { kind: 'success' | 'warning' | 'info'; message: string } {
  if (!r.applied)
    return { kind: 'info', message: 'Nothing to delete; nothing changed' }
  const deleted = r.deletedIds.length
  const failed = r.failures.length
  const d = `${deleted} deployment${deleted === 1 ? '' : 's'} deleted`
  if (failed === 0) return { kind: 'success', message: d }
  return {
    kind: 'warning',
    message: `${d}, ${failed} could not be deleted`,
  }
}
