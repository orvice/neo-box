import { timestampFromDate } from '@bufbuild/protobuf/wkt'
import { describe, expect, it } from 'vitest'
import { create } from '@bufbuild/protobuf'
import {
  HetznerMetricsPointSchema,
  HetznerMetricsSeriesSchema,
  HetznerMetricsWindow,
} from '@/gen/neobox/v1/hetzner_pb'
import {
  formatMetricsAxisTick,
  formatMetricValue,
  groupMetricsSeriesByUnit,
  mergeMetricsSeries,
  metricSeriesLabel,
  metricUnitGroup,
  metricsWindowLabel,
  metricsChartConfig,
} from './server-metrics'

describe('metrics window labels', () => {
  it('labels each window for the UI', () => {
    expect(metricsWindowLabel(HetznerMetricsWindow.ONE_HOUR)).toBe('1h')
    expect(metricsWindowLabel(HetznerMetricsWindow.TWENTY_FOUR_HOURS)).toBe('24h')
    expect(metricsWindowLabel(HetznerMetricsWindow.SEVEN_DAYS)).toBe('7d')
    expect(metricsWindowLabel(HetznerMetricsWindow.THIRTY_DAYS)).toBe('30d')
  })
})

describe('metric value formatting', () => {
  it('formats CPU as percent', () => {
    expect(formatMetricValue('cpu', 42.456)).toBe('42.5%')
  })

  it('formats disk IOPS as compact counts', () => {
    expect(formatMetricValue('disk_read', 12500)).toBe('12.5K')
  })

  it('formats network and disk bandwidth as bytes per second', () => {
    expect(formatMetricValue('network_in', 1_500_000)).toBe('1.4 MB/s')
    expect(formatMetricValue('disk_write_bandwidth', 1024)).toBe('1.0 KB/s')
  })
})

describe('mergeMetricsSeries', () => {
  const t0 = new Date('2026-06-01T12:00:00Z')
  const t1 = new Date('2026-06-01T12:05:00Z')

  it('merges series on a shared timeline and leaves gaps empty', () => {
    const cpu = create(HetznerMetricsSeriesSchema, {
      name: 'cpu',
      points: [
        create(HetznerMetricsPointSchema, {
          timestamp: timestampFromDate(t0),
          value: 10,
        }),
        create(HetznerMetricsPointSchema, {
          timestamp: timestampFromDate(t1),
          value: 20,
        }),
      ],
    })
    const networkIn = create(HetznerMetricsSeriesSchema, {
      name: 'network_in',
      points: [
        create(HetznerMetricsPointSchema, {
          timestamp: timestampFromDate(t1),
          value: 1000,
        }),
      ],
    })

    const { rows, keys } = mergeMetricsSeries([cpu, networkIn])
    expect(keys).toEqual(['cpu', 'network_in'])
    expect(rows).toHaveLength(2)
    expect(rows[0].cpu).toBe(10)
    expect(rows[0].network_in).toBeUndefined()
    expect(rows[1].cpu).toBe(20)
    expect(rows[1].network_in).toBe(1000)
  })

  it('builds chart config with human labels', () => {
    const series = create(HetznerMetricsSeriesSchema, { name: 'disk_read', points: [] })
    const cfg = metricsChartConfig([series])
    expect(cfg.disk_read?.label).toBe(metricSeriesLabel('disk_read'))
  })
})

describe('groupMetricsSeriesByUnit', () => {
  it('splits disk IOPS and bandwidth and orders names within a unit', () => {
    const diskRead = create(HetznerMetricsSeriesSchema, {
      name: 'disk_write',
      points: [],
    })
    const diskBw = create(HetznerMetricsSeriesSchema, {
      name: 'disk_read_bandwidth',
      points: [],
    })
    const groups = groupMetricsSeriesByUnit([diskBw, diskRead])
    expect(metricUnitGroup('disk_read_bandwidth')).toBe('bandwidth')
    expect(groups.get('iops')?.map((s) => s.name)).toEqual(['disk_write'])
    expect(groups.get('bandwidth')?.map((s) => s.name)).toEqual([
      'disk_read_bandwidth',
    ])
  })
})

describe('formatMetricsAxisTick', () => {
  const ts = new Date('2026-06-15T14:30:00Z').getTime()

  it('formats ticks based on the selected window', () => {
    expect(formatMetricsAxisTick(ts, HetznerMetricsWindow.ONE_HOUR)).toMatch(/14:30/)
    expect(formatMetricsAxisTick(ts, HetznerMetricsWindow.TWENTY_FOUR_HOURS)).toMatch(
      /14:30/
    )
    expect(formatMetricsAxisTick(ts, HetznerMetricsWindow.SEVEN_DAYS)).toMatch(/Jun/)
    expect(formatMetricsAxisTick(ts, HetznerMetricsWindow.THIRTY_DAYS)).toMatch(
      /Jun 15/
    )
  })
})