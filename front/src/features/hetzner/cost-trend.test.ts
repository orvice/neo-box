import { HetznerDailySnapshotSchema } from '@/gen/neobox/v1/hetzner_pb'
import { create } from '@bufbuild/protobuf'
import { describe, expect, it } from 'vitest'
import {
  alertsSummary,
  budgetUsage,
  budgetUsageLabel,
  costAxisMax,
  costTicks,
  costTrend,
  formatCostDelta,
  formatEURTick,
  parseBudgetInput,
  toCostRows,
} from './cost-trend'

function snap(day: string, total: number, extra: Record<string, number> = {}) {
  return create(HetznerDailySnapshotSchema, {
    day,
    totalEurNet: total,
    serversEurNet: total / 2,
    ...extra,
  })
}

describe('toCostRows', () => {
  it('maps snapshots to rows and sorts them oldest first', () => {
    const rows = toCostRows([
      snap('2026-06-03', 30, { backupsEurNet: 1.5, floatingIpsEurNet: 3 }),
      snap('2026-06-01', 10, { outgoingTrafficBytes: 2048n as never }),
    ])
    expect(rows.map((r) => r.day)).toEqual(['2026-06-01', '2026-06-03'])
    expect(rows[0]).toMatchObject({
      total: 10,
      servers: 5,
      outgoingBytes: 2048,
    })
    expect(rows[1]).toMatchObject({ total: 30, backups: 1.5, floatingIps: 3 })
  })

  it('does not reorder or mutate its input', () => {
    const input = [snap('2026-06-02', 2), snap('2026-06-01', 1)]
    toCostRows(input)
    expect(input.map((s) => s.day)).toEqual(['2026-06-02', '2026-06-01'])
  })

  it('carries the budget on every row, or null when there is none', () => {
    const input = [snap('2026-06-01', 10), snap('2026-06-02', 12)]
    expect(toCostRows(input, 25).map((r) => r.budget)).toEqual([25, 25])
    expect(toCostRows(input, 0).map((r) => r.budget)).toEqual([null, null])
    expect(toCostRows(input).map((r) => r.budget)).toEqual([null, null])
  })

  it('handles no data', () => {
    expect(toCostRows(undefined)).toEqual([])
    expect(toCostRows([])).toEqual([])
  })
})

describe('costTrend', () => {
  const rows = (...totals: number[]) =>
    toCostRows(totals.map((t, i) => snap(`2026-06-0${i + 1}`, t)))

  it('needs two days', () => {
    expect(costTrend(rows())).toBeNull()
    expect(costTrend(rows(10))).toBeNull()
  })

  it('compares the last day with the first', () => {
    expect(costTrend(rows(20, 25, 22.5))).toEqual({
      days: 3,
      first: 20,
      latest: 22.5,
      delta: 2.5,
      deltaPct: 12.5,
    })
  })

  it('has no percentage from a zero start', () => {
    expect(costTrend(rows(0, 5))).toMatchObject({ delta: 5, deltaPct: null })
  })

  it('formats increases, decreases and no change', () => {
    expect(formatCostDelta(costTrend(rows(20, 22.5))!)).toBe('+€2.50 (+12.5%)')
    expect(formatCostDelta(costTrend(rows(25, 24))!)).toBe('−€1.00 (−4%)')
    expect(formatCostDelta(costTrend(rows(25, 25))!)).toBe('no change')
    expect(formatCostDelta(costTrend(rows(0, 5))!)).toBe('+€5.00')
  })
})

describe('axis', () => {
  it('uses round ticks that cover the maximum', () => {
    expect(costTicks(0)).toEqual([0])
    expect(costTicks(31.23)).toEqual([0, 10, 20, 30, 40])
    expect(costTicks(100)).toEqual([0, 25, 50, 75, 100])
    expect(costTicks(7.2)).toEqual([0, 2, 4, 6, 8])
    expect(costTicks(0.9)).toEqual([0, 0.25, 0.5, 0.75, 1])
    for (const max of [0.3, 3, 17.3, 99, 250, 1234]) {
      const ticks = costTicks(max)
      expect(ticks[ticks.length - 1]).toBeGreaterThanOrEqual(max)
      expect(ticks.length).toBeLessThanOrEqual(7)
    }
  })

  it('makes room for the budget line', () => {
    const rows = toCostRows(
      [snap('2026-06-01', 10), snap('2026-06-02', 12)],
      40
    )
    expect(costAxisMax(rows)).toBe(40)
    expect(costAxisMax(toCostRows([snap('2026-06-01', 50)], 40))).toBe(50)
    expect(costAxisMax([])).toBe(0)
  })

  it('labels ticks without needless decimals', () => {
    expect(formatEURTick(0)).toBe('€0')
    expect(formatEURTick(20)).toBe('€20')
    expect(formatEURTick(1500)).toBe('€1,500')
    expect(formatEURTick(2.5)).toBe('€2.50')
  })
})

describe('budget', () => {
  it('reports usage against the budget', () => {
    expect(budgetUsage(10, 0)).toBeNull()
    expect(budgetUsage(10, -5)).toBeNull()
    expect(budgetUsage(10, 40)).toEqual({
      budget: 40,
      percent: 25,
      over: false,
    })
    expect(budgetUsage(40, 40)).toEqual({
      budget: 40,
      percent: 100,
      over: false,
    })
    expect(budgetUsage(60, 40)).toEqual({
      budget: 40,
      percent: 150,
      over: true,
    })
  })

  it('words the usage', () => {
    expect(budgetUsageLabel(null)).toBe('No budget set')
    expect(budgetUsageLabel(budgetUsage(10, 40))).toBe(
      '25% of the €40.00 budget'
    )
    expect(budgetUsageLabel(budgetUsage(60, 40))).toBe(
      '150% of the €40.00 budget — over budget'
    )
  })

  it('parses the budget field', () => {
    expect(parseBudgetInput('')).toEqual({ ok: true, value: 0 })
    expect(parseBudgetInput('  ')).toEqual({ ok: true, value: 0 })
    expect(parseBudgetInput('0')).toEqual({ ok: true, value: 0 })
    expect(parseBudgetInput('49.999')).toEqual({ ok: true, value: 50 })
    expect(parseBudgetInput(' 12.5 ')).toEqual({ ok: true, value: 12.5 })
    for (const bad of ['-1', 'abc', 'NaN', 'Infinity', '2000000']) {
      expect(parseBudgetInput(bad).ok).toBe(false)
    }
  })

  it('summarises alerts for the connection card', () => {
    expect(alertsSummary(undefined)).toBe('Alerts on')
    expect(alertsSummary({ monthlyBudgetEur: 0, alertsEnabled: true })).toBe(
      'Alerts on · no budget'
    )
    expect(alertsSummary({ monthlyBudgetEur: 50, alertsEnabled: true })).toBe(
      'Alerts on · budget €50.00/month'
    )
    expect(alertsSummary({ monthlyBudgetEur: 50, alertsEnabled: false })).toBe(
      'Alerts off'
    )
  })
})
