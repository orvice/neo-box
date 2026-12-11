import { timestampFromDate } from '@bufbuild/protobuf/wkt'
import { Code, ConnectError } from '@connectrpc/connect'
import { describe, expect, it } from 'vitest'
import { HetznerFindingKind } from '@/gen/neobox/v1/hetzner_pb'
import {
  findingTone,
  formatEUR,
  formatReadIssueSource,
  formatRelativeTime,
  hetznerProblem,
  trafficQuotaPercent,
  trafficQuotaLabel,
} from './format'

describe('hetzner format helpers', () => {
  it('formats EUR net amounts', () => {
    expect(formatEUR(0)).toBe('€0.00')
    expect(formatEUR(12.5)).toBe('€12.50')
    expect(formatEUR(1234.567)).toBe('€1,234.57')
  })

  it('computes traffic quota usage percentage', () => {
    expect(trafficQuotaPercent(0, 0)).toBeNull()
    expect(trafficQuotaPercent(400, 0)).toBeNull()
    expect(trafficQuotaPercent(0, 1_000_000_000)).toBe(0)
    expect(trafficQuotaPercent(850_000_000, 1_000_000_000)).toBe(85)
    expect(trafficQuotaPercent(1_500_000_000, 1_000_000_000)).toBe(100)
  })

  it('labels traffic quota usage for display', () => {
    expect(trafficQuotaLabel(500_000_000, 1_000_000_000)).toBe('50% of included')
    expect(trafficQuotaLabel(900_000_000, 1_000_000_000)).toBe(
      '90% of included'
    )
    expect(trafficQuotaLabel(500_000_000, 0)).toBe('No included quota')
  })

  it('formats relative time from a fixed now', () => {
    const now = new Date('2026-06-01T12:00:00Z')
    expect(
      formatRelativeTime(
        timestampFromDate(new Date('2026-06-01T11:30:00Z')),
        now
      )
    ).toBe('30m ago')
    expect(
      formatRelativeTime(
        timestampFromDate(new Date('2026-05-31T12:00:00Z')),
        now
      )
    ).toBe('1d ago')
    expect(
      formatRelativeTime(
        timestampFromDate(new Date('2026-06-01T13:00:00Z')),
        now
      )
    ).toBe('in 1h')
    expect(formatRelativeTime(undefined, now)).toBe('-')
  })

  it('maps finding kinds to presentation tones', () => {
    expect(findingTone(HetznerFindingKind.UNATTACHED_VOLUME)).toBe('warning')
    expect(findingTone(HetznerFindingKind.SERVER_TRAFFIC_QUOTA_HIGH)).toBe(
      'warning'
    )
    expect(findingTone(HetznerFindingKind.SERVER_POWERED_OFF)).toBe('info')
    expect(findingTone(HetznerFindingKind.UNSPECIFIED)).toBe('muted')
  })

  it('labels partial-read issue sources', () => {
    expect(formatReadIssueSource('servers')).toBe('Servers')
    expect(formatReadIssueSource('pricing')).toBe('Pricing')
    expect(formatReadIssueSource('floating_ips')).toBe('Floating IPs')
  })

  it('maps Connect errors to hetzner problem kinds', () => {
    expect(
      hetznerProblem(new ConnectError('bad token', Code.FailedPrecondition))
        .kind
    ).toBe('credentials')
    expect(
      hetznerProblem(new ConnectError('forbidden', Code.PermissionDenied)).kind
    ).toBe('permission')
    expect(
      hetznerProblem(new ConnectError('slow down', Code.ResourceExhausted))
        .kind
    ).toBe('rate-limit')
  })
})