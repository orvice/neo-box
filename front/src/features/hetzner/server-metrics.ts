import { timestampDate } from '@bufbuild/protobuf/wkt'
import type { ChartConfig } from '@/components/ui/chart'
import {
  HetznerMetricsWindow,
  type HetznerMetricsSeries,
} from '@/gen/neobox/v1/hetzner_pb'
import { formatBytes } from '@/lib/format'
import { formatCompact } from '@/features/wasabi/format'
import { METRIC_PALETTE } from './palette'

export type MetricsChartRow = {
  /** Epoch ms for axis sorting. */
  t: number
  /** ISO string for keys and table rows. */
  at: string
  [seriesKey: string]: number | string | undefined
}

const WINDOW_LABELS: Record<HetznerMetricsWindow, string> = {
  [HetznerMetricsWindow.UNSPECIFIED]: '—',
  [HetznerMetricsWindow.ONE_HOUR]: '1h',
  [HetznerMetricsWindow.TWENTY_FOUR_HOURS]: '24h',
  [HetznerMetricsWindow.SEVEN_DAYS]: '7d',
  [HetznerMetricsWindow.THIRTY_DAYS]: '30d',
}

export const METRICS_WINDOWS = [
  HetznerMetricsWindow.ONE_HOUR,
  HetznerMetricsWindow.TWENTY_FOUR_HOURS,
  HetznerMetricsWindow.SEVEN_DAYS,
  HetznerMetricsWindow.THIRTY_DAYS,
] as const

export function metricsWindowLabel(window: HetznerMetricsWindow) {
  return WINDOW_LABELS[window] ?? '—'
}

export function seriesDataKey(name: string) {
  return name.replace(/\./g, '_')
}

const SERIES_LABELS: Record<string, string> = {
  cpu: 'CPU',
  disk_read: 'Disk read IOPS',
  disk_write: 'Disk write IOPS',
  disk_read_bandwidth: 'Disk read',
  disk_write_bandwidth: 'Disk write',
  network_in: 'Network in',
  network_out: 'Network out',
}

export function metricSeriesLabel(name: string) {
  return (
    SERIES_LABELS[name] ??
    name.replace(/_/g, ' ').replace(/\b\w/g, (c) => c.toUpperCase())
  )
}

function isCpuSeries(name: string) {
  return name === 'cpu' || name.endsWith('.cpu')
}

function isIopsSeries(name: string) {
  if (name.includes('bandwidth')) return false
  return (
    name.includes('iops') || name.endsWith('_read') || name.endsWith('_write')
  )
}

function isBandwidthSeries(name: string) {
  return name.includes('bandwidth') || name.startsWith('network_')
}

function isPpsSeries(name: string) {
  return name.includes('pps')
}

export type MetricUnitGroup = 'cpu' | 'iops' | 'bandwidth' | 'pps' | 'other'

export function metricUnitGroup(name: string): MetricUnitGroup {
  if (isCpuSeries(name)) return 'cpu'
  if (isPpsSeries(name)) return 'pps'
  if (isBandwidthSeries(name)) return 'bandwidth'
  if (isIopsSeries(name)) return 'iops'
  return 'other'
}

/** Groups metric series so each chart shares one unit (IOPS vs bytes/s vs pps). */
export function groupMetricsSeriesByUnit(
  series: HetznerMetricsSeries[]
): Map<MetricUnitGroup, HetznerMetricsSeries[]> {
  const groups = new Map<MetricUnitGroup, HetznerMetricsSeries[]>()
  for (const s of series) {
    const unit = metricUnitGroup(s.name)
    const bucket = groups.get(unit)
    if (bucket) {
      bucket.push(s)
    } else {
      groups.set(unit, [s])
    }
  }
  for (const [unit, bucket] of groups) {
    bucket.sort((a, b) => a.name.localeCompare(b.name))
    groups.set(unit, bucket)
  }
  return groups
}

/** Value formatter for tooltips and table cells. */
export function formatMetricValue(name: string, value: number) {
  if (isCpuSeries(name)) return `${value.toFixed(1)}%`
  if (isIopsSeries(name) && !isBandwidthSeries(name)) {
    return formatCompact(value)
  }
  if (isBandwidthSeries(name)) {
    return `${formatBytes(value)}/s`
  }
  return formatCompact(value)
}

export function formatMetricsAxisTick(
  timestampMs: number,
  window: HetznerMetricsWindow,
  timeZone = 'UTC'
) {
  const d = new Date(timestampMs)
  if (window === HetznerMetricsWindow.ONE_HOUR) {
    return d.toLocaleTimeString('en-GB', {
      hour: '2-digit',
      minute: '2-digit',
      timeZone,
    })
  }
  if (window === HetznerMetricsWindow.TWENTY_FOUR_HOURS) {
    return d.toLocaleTimeString('en-GB', {
      hour: '2-digit',
      minute: '2-digit',
      timeZone,
    })
  }
  if (window === HetznerMetricsWindow.SEVEN_DAYS) {
    return d.toLocaleDateString('en-US', {
      month: 'short',
      day: 'numeric',
      timeZone,
    })
  }
  return d.toLocaleDateString('en-US', {
    month: 'short',
    day: 'numeric',
    timeZone,
  })
}

export function formatMetricsTimestamp(at: string, timeZone = 'UTC') {
  if (!at) return '-'
  const d = new Date(at)
  return d.toLocaleString('en-GB', { timeZone })
}

/**
 * Aligns metric series on a shared timeline for Recharts. Missing samples at a
 * timestamp are left undefined (gaps).
 */
export function mergeMetricsSeries(series: HetznerMetricsSeries[]): {
  rows: MetricsChartRow[]
  keys: string[]
} {
  const keys = series.map((s) => seriesDataKey(s.name))
  const byTs = new Map<number, MetricsChartRow>()

  for (const s of series) {
    const key = seriesDataKey(s.name)
    for (const p of s.points) {
      if (!p.timestamp) continue
      const t = timestampDate(p.timestamp).getTime()
      const at = new Date(t).toISOString()
      let row = byTs.get(t)
      if (!row) {
        row = { t, at }
        byTs.set(t, row)
      }
      row[key] = p.value
    }
  }

  const rows = [...byTs.values()].sort((a, b) => a.t - b.t)
  return { rows, keys }
}

export function metricsChartConfig(series: HetznerMetricsSeries[]): ChartConfig {
  const cfg: ChartConfig = {}
  series.forEach((s, i) => {
    const key = seriesDataKey(s.name)
    const theme = METRIC_PALETTE[i % METRIC_PALETTE.length]
    cfg[key] = { label: metricSeriesLabel(s.name), theme }
  })
  return cfg
}