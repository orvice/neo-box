import type { HetznerServerSummary, HetznerServerType } from '@/gen/neobox/v1/hetzner_pb'
import { trafficQuotaPercent } from './format'

export type ServerFilters = {
  query: string
  status: string
  location: string
  labelKey: string
  labelValue: string
}

export type ServerStatusTone = 'success' | 'warning' | 'muted' | 'danger'

export type TrafficQuotaState = 'none' | 'ok' | 'warning' | 'critical'

/** Parses `key` or `key=value` from the label filter field. */
export function parseLabelFilter(input: string): {
  labelKey: string
  labelValue: string
} {
  const trimmed = input.trim()
  if (!trimmed) return { labelKey: '', labelValue: '' }
  const eq = trimmed.indexOf('=')
  if (eq === -1) return { labelKey: trimmed, labelValue: '' }
  return {
    labelKey: trimmed.slice(0, eq).trim(),
    labelValue: trimmed.slice(eq + 1).trim(),
  }
}

function haystack(server: HetznerServerSummary): string {
  const labelText = Object.entries(server.labels ?? {})
    .flatMap(([k, v]) => [k, v])
    .join(' ')
  return [
    server.name,
    server.ipv4,
    server.ipv6,
    server.location,
    server.datacenter,
    ...server.privateIps,
    labelText,
  ]
    .join(' ')
    .toLowerCase()
}

/** Client-side AND filter for servers already read from Hetzner. */
export function filterServers(
  servers: HetznerServerSummary[],
  filters: ServerFilters
): HetznerServerSummary[] {
  const q = filters.query.trim().toLowerCase()
  const status = filters.status.trim().toLowerCase()
  const location = filters.location.trim().toLowerCase()
  const labelKey = filters.labelKey.trim()
  const labelValue = filters.labelValue.trim()

  return servers.filter((s) => {
    if (status && s.status.toLowerCase() !== status) return false
    if (location) {
      const loc = `${s.location} ${s.datacenter}`.toLowerCase()
      if (!loc.includes(location)) return false
    }
    if (labelKey) {
      if (!(labelKey in (s.labels ?? {}))) return false
      if (labelValue && s.labels[labelKey] !== labelValue) return false
    }
    if (q && !haystack(s).includes(q)) return false
    return true
  })
}

export function uniqueServerStatuses(servers: HetznerServerSummary[]) {
  return [...new Set(servers.map((s) => s.status).filter(Boolean))].sort((a, b) =>
    a.localeCompare(b)
  )
}

export function uniqueServerLocations(servers: HetznerServerSummary[]) {
  const set = new Set<string>()
  for (const s of servers) {
    if (s.location) set.add(s.location)
    if (s.datacenter && s.datacenter !== s.location) set.add(s.datacenter)
  }
  return [...set].sort((a, b) => a.localeCompare(b))
}

export function formatServerSpecs(type: HetznerServerType | undefined) {
  if (!type) return '-'
  const ramGb = Math.round(Number(type.memoryMb) / 1024)
  const diskGb = Number(type.diskGb)
  return `${type.cores} vCPU · ${ramGb} GB RAM · ${diskGb} GB disk`
}

export function serverStatusPresentation(status: string): {
  label: string
  tone: ServerStatusTone
} {
  const raw = status || 'unknown'
  const label = raw
    .replace(/_/g, ' ')
    .replace(/\b\w/g, (c) => c.toUpperCase())
  switch (raw) {
    case 'running':
      return { label: 'Running', tone: 'success' }
    case 'off':
      return { label: 'Powered off', tone: 'muted' }
    case 'deleting':
      return { label, tone: 'danger' }
    case 'initializing':
    case 'starting':
    case 'stopping':
    case 'rebuilding':
    case 'migrating':
      return { label, tone: 'warning' }
    default:
      return { label, tone: 'muted' }
  }
}

export function trafficQuotaState(
  outgoingBytes: bigint | number,
  includedBytes: bigint | number
): TrafficQuotaState {
  const pct = trafficQuotaPercent(outgoingBytes, includedBytes)
  if (pct === null) return 'none'
  if (pct >= 100) return 'critical'
  if (pct >= 80) return 'warning'
  return 'ok'
}

export function emptyServersMessage(total: number, filters: ServerFilters) {
  const active =
    filters.query.trim() ||
    filters.status.trim() ||
    filters.location.trim() ||
    filters.labelKey.trim() ||
    filters.labelValue.trim()
  if (!total) return 'No servers in this project.'
  if (active) return 'No servers match the current filters.'
  return 'No servers in this project.'
}