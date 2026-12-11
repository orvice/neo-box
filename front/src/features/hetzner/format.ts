import { type Connection } from '@/api/connections'
import { HetznerFindingKind } from '@/gen/neobox/v1/hetzner_pb'
import { timestampDate, type Timestamp } from '@bufbuild/protobuf/wkt'
import { Code, ConnectError } from '@connectrpc/connect'

export const API_TOKEN_DOCS =
  'https://docs.hetzner.cloud/#authentication'

/** The non-secret Hetzner config of a connection, if it is one. */
export function hetznerConfig(connection: Connection | undefined) {
  return connection?.config.case === 'hetznerCloud'
    ? connection.config.value
    : undefined
}

const eur = new Intl.NumberFormat('en-IE', {
  style: 'currency',
  currency: 'EUR',
  minimumFractionDigits: 2,
  maximumFractionDigits: 2,
})

/** EUR net, matching Hetzner pricing display. */
export function formatEUR(value: number) {
  return eur.format(value)
}

/**
 * Share of included monthly traffic used (0–100), or null when quota is unknown
 * or zero.
 */
export function trafficQuotaPercent(
  outgoingBytes: bigint | number,
  includedBytes: bigint | number
): number | null {
  const included = Number(includedBytes)
  if (!(included > 0)) return null
  const outgoing = Number(outgoingBytes)
  const pct = (outgoing / included) * 100
  return Math.min(100, Math.max(0, Math.round(pct)))
}

/** Short label for outgoing vs included traffic on lists and detail. */
export function trafficQuotaLabel(
  outgoingBytes: bigint | number,
  includedBytes: bigint | number
) {
  const pct = trafficQuotaPercent(outgoingBytes, includedBytes)
  if (pct === null) return 'No included quota'
  return `${pct}% of included`
}

const MINUTE = 60_000
const HOUR = 60 * MINUTE
const DAY = 24 * HOUR

/** Relative phrase such as "3h ago" or "in 2d" from a reference time. */
export function formatRelativeTime(
  ts: Timestamp | undefined,
  now = new Date()
) {
  if (!ts) return '-'
  const then = timestampDate(ts)
  const diff = then.getTime() - now.getTime()
  const abs = Math.abs(diff)
  const future = diff > 0
  const suffix = future ? '' : ' ago'
  const prefix = future ? 'in ' : ''

  if (abs < MINUTE) return future ? 'soon' : 'just now'
  if (abs < HOUR) {
    const m = Math.round(abs / MINUTE)
    return `${prefix}${m}m${suffix}`
  }
  if (abs < DAY) {
    const h = Math.round(abs / HOUR)
    return `${prefix}${h}h${suffix}`
  }
  const d = Math.round(abs / DAY)
  return `${prefix}${d}d${suffix}`
}

export type FindingTone = 'warning' | 'info' | 'muted'

export function findingTone(kind: HetznerFindingKind): FindingTone {
  switch (kind) {
    case HetznerFindingKind.UNATTACHED_VOLUME:
    case HetznerFindingKind.UNATTACHED_PRIMARY_IP:
    case HetznerFindingKind.UNATTACHED_FLOATING_IP:
    case HetznerFindingKind.SERVER_TRAFFIC_QUOTA_HIGH:
      return 'warning'
    case HetznerFindingKind.SERVER_POWERED_OFF:
      return 'info'
    default:
      return 'muted'
  }
}

const ISSUE_SOURCE_LABELS: Record<string, string> = {
  servers: 'Servers',
  volumes: 'Volumes',
  images: 'Snapshots & backups',
  firewalls: 'Firewalls',
  networks: 'Private networks',
  load_balancers: 'Load balancers',
  primary_ips: 'Primary IPs',
  floating_ips: 'Floating IPs',
  ssh_keys: 'SSH keys',
  pricing: 'Pricing',
}

export function formatReadIssueSource(source: string) {
  return (
    ISSUE_SOURCE_LABELS[source] ??
    source.replace(/_/g, ' ').replace(/\b\w/g, (c) => c.toUpperCase())
  )
}

export type HetznerProblem = {
  kind: 'permission' | 'credentials' | 'rate-limit' | 'notfound' | 'error'
  title: string
  message: string
}

export function hetznerProblem(err: unknown): HetznerProblem {
  if (err instanceof ConnectError) {
    const msg = err.rawMessage
    switch (err.code) {
      case Code.PermissionDenied:
        return {
          kind: 'permission',
          title: 'The API token lacks permission for this request',
          message: msg,
        }
      case Code.FailedPrecondition:
        return {
          kind: 'credentials',
          title: 'Hetzner rejected the API token',
          message: msg,
        }
      case Code.ResourceExhausted:
        return {
          kind: 'rate-limit',
          title: 'Hetzner rate limit reached',
          message: msg,
        }
      case Code.NotFound:
        return { kind: 'notfound', title: 'Not found', message: msg }
    }
    return {
      kind: 'error',
      title: 'Could not read from Hetzner Cloud',
      message: msg,
    }
  }
  return {
    kind: 'error',
    title: 'Could not read from Hetzner Cloud',
    message: err instanceof Error ? err.message : String(err),
  }
}