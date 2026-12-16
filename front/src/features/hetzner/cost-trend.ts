import type { HetznerDailySnapshot } from '@/gen/neobox/v1/hetzner_pb'
import { formatEUR } from './format'

/** One day of the estimated monthly cost trend (EUR net). */
export type CostRow = {
  /** UTC day, YYYY-MM-DD. */
  day: string
  total: number
  servers: number
  backups: number
  primaryIpv4: number
  volumes: number
  snapshots: number
  loadBalancers: number
  floatingIps: number
  /** Month-to-date outgoing traffic of all servers, bytes. */
  outgoingBytes: number
  /** The connection's monthly budget, or null when none is set. */
  budget: number | null
}

/** The ranges the trend card offers; the backend allows up to 366 days. */
export const COST_RANGES = [
  { days: 30, label: '30 days' },
  { days: 90, label: '90 days' },
] as const

export const COST_BREAKDOWN: {
  key: Exclude<keyof CostRow, 'day' | 'budget' | 'outgoingBytes'>
  label: string
}[] = [
  { key: 'total', label: 'Total' },
  { key: 'servers', label: 'Servers' },
  { key: 'backups', label: 'Backups' },
  { key: 'primaryIpv4', label: 'Primary IPv4' },
  { key: 'volumes', label: 'Volumes' },
  { key: 'snapshots', label: 'Snapshots' },
  { key: 'loadBalancers', label: 'Load balancers' },
  { key: 'floatingIps', label: 'Floating IPs' },
]

/**
 * Snapshots as chart rows, oldest day first (the API already sorts, but the
 * chart must not depend on it). A budget of 0 or less means none.
 */
export function toCostRows(
  snapshots: readonly HetznerDailySnapshot[] | undefined,
  budgetEur = 0
): CostRow[] {
  const budget = budgetEur > 0 ? budgetEur : null
  return (snapshots ?? [])
    .map((s) => ({
      day: s.day,
      total: s.totalEurNet,
      servers: s.serversEurNet,
      backups: s.backupsEurNet,
      primaryIpv4: s.primaryIpv4EurNet,
      volumes: s.volumesEurNet,
      snapshots: s.snapshotsEurNet,
      loadBalancers: s.loadBalancersEurNet,
      floatingIps: s.floatingIpsEurNet,
      outgoingBytes: Number(s.outgoingTrafficBytes),
      budget,
    }))
    .sort((a, b) => a.day.localeCompare(b.day))
}

/** How the estimate moved from the first to the last row of a range. */
export type CostTrend = {
  days: number
  first: number
  latest: number
  delta: number
  /** Null when the first value is 0, so no percentage exists. */
  deltaPct: number | null
}

/** Null with fewer than two rows: one day has no trend. */
export function costTrend(rows: readonly CostRow[]): CostTrend | null {
  if (rows.length < 2) return null
  const first = rows[0].total
  const latest = rows[rows.length - 1].total
  const delta = Math.round((latest - first) * 100) / 100
  return {
    days: rows.length,
    first,
    latest,
    delta,
    deltaPct: first > 0 ? Math.round((delta / first) * 1000) / 10 : null,
  }
}

/** "+€3.20 (+12.5%)", "−€1.00 (−4%)" or "no change". */
export function formatCostDelta(t: CostTrend): string {
  if (t.delta === 0) return 'no change'
  const sign = t.delta > 0 ? '+' : '−'
  const amount = formatEUR(Math.abs(t.delta))
  if (t.deltaPct === null) return `${sign}${amount}`
  const pct = Number(Math.abs(t.deltaPct).toFixed(1))
  return `${sign}${amount} (${sign}${pct}%)`
}

/**
 * Round Y axis ticks from 0 up to at least `max`, in steps of 1, 2, 2.5, 5 or
 * 10 times a power of ten, so the axis reads €0 / €20 / €40 rather than
 * €0 / €17.3 / €34.6.
 */
export function costTicks(max: number, count = 4): number[] {
  if (!(max > 0)) return [0]
  const raw = max / count
  const magnitude = 10 ** Math.floor(Math.log10(raw))
  const step =
    ([1, 2, 2.5, 5, 10].find((m) => m * magnitude >= raw) ?? 10) * magnitude
  const ticks = [0]
  while (ticks[ticks.length - 1] < max - 1e-9) {
    ticks.push(Math.round(ticks.length * step * 100) / 100)
  }
  return ticks
}

/** The top of the Y axis: the larger of the data and the budget line. */
export function costAxisMax(rows: readonly CostRow[]): number {
  return rows.reduce((m, r) => Math.max(m, r.total, r.budget ?? 0), 0)
}

/** "€20" for whole amounts, "€2.50" otherwise; for axis labels. */
export function formatEURTick(value: number): string {
  return Number.isInteger(value)
    ? `€${value.toLocaleString('en-US')}`
    : formatEUR(value)
}

export type BudgetUsage = {
  budget: number
  /** Share of the budget the estimate uses, whole percent (may be over 100). */
  percent: number
  over: boolean
}

/** Null when no budget is set. */
export function budgetUsage(total: number, budget: number): BudgetUsage | null {
  if (!(budget > 0)) return null
  return {
    budget,
    percent: Math.round((total / budget) * 100),
    over: total > budget,
  }
}

export function budgetUsageLabel(u: BudgetUsage | null): string {
  if (!u) return 'No budget set'
  return `${u.percent}% of the ${formatEUR(u.budget)} budget${u.over ? ' — over budget' : ''}`
}

export type BudgetInput =
  { ok: true; value: number } | { ok: false; error: string }

export const MAX_BUDGET_EUR = 1_000_000

/** An empty field is 0: no budget alert. Cents are rounded away. */
export function parseBudgetInput(raw: string): BudgetInput {
  const text = raw.trim()
  if (text === '') return { ok: true, value: 0 }
  const n = Number(text)
  if (!Number.isFinite(n) || n < 0) {
    return { ok: false, error: 'Budget must be empty, 0, or a positive number' }
  }
  if (n > MAX_BUDGET_EUR) {
    return {
      ok: false,
      error: `Budget must be at most €${MAX_BUDGET_EUR.toLocaleString('en-US')}`,
    }
  }
  return { ok: true, value: Math.round(n * 100) / 100 }
}

/** The connection card's second line: budget and alert state. */
export function alertsSummary(
  cfg: { monthlyBudgetEur: number; alertsEnabled: boolean } | undefined
): string {
  if (!cfg) return 'Alerts on'
  if (!cfg.alertsEnabled) return 'Alerts off'
  return cfg.monthlyBudgetEur > 0
    ? `Alerts on · budget ${formatEUR(cfg.monthlyBudgetEur)}/month`
    : 'Alerts on · no budget'
}
