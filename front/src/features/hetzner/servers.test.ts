import { create } from '@bufbuild/protobuf'
import { HetznerServerSummarySchema } from '@/gen/neobox/v1/hetzner_pb'
import { describe, expect, it } from 'vitest'
import {
  emptyServersMessage,
  filterServers,
  formatServerSpecs,
  parseLabelFilter,
  serverStatusPresentation,
  trafficQuotaState,
  type ServerFilters,
} from './servers'

const server = (
  init: Parameters<typeof create<typeof HetznerServerSummarySchema>>[1]
) => create(HetznerServerSummarySchema, init)

const base: ServerFilters = {
  query: '',
  status: '',
  location: '',
  labelKey: '',
  labelValue: '',
}

const fixtures = [
  server({
    id: '1',
    name: 'web-1',
    status: 'running',
    location: 'fsn1',
    datacenter: 'fsn1-dc14',
    ipv4: '159.69.1.1',
    ipv6: '2a01:4f8:1c1c:1::1',
    privateIps: ['10.0.0.2'],
    labels: { env: 'prod', role: 'web' },
    serverType: {
      name: 'cx22',
      description: '',
      cores: 2,
      memoryMb: 4096n,
      diskGb: 40n,
    },
    traffic: {
      outgoingBytes: 500_000_000n,
      ingoingBytes: 100_000_000n,
      includedBytes: 1_000_000_000n,
    },
  }),
  server({
    id: '2',
    name: 'db-1',
    status: 'off',
    location: 'nbg1',
    datacenter: 'nbg1-dc3',
    ipv4: '78.46.2.2',
    privateIps: ['10.0.1.5'],
    labels: { env: 'staging' },
    serverType: {
      name: 'cx22',
      description: '',
      cores: 2,
      memoryMb: 4096n,
      diskGb: 40n,
    },
    traffic: {
      outgoingBytes: 0n,
      ingoingBytes: 0n,
      includedBytes: 1_000_000_000n,
    },
  }),
  server({
    id: '3',
    name: 'cache',
    status: 'running',
    location: 'hel1',
    datacenter: 'hel1-dc2',
    ipv6: '2a01:4f8:c17:ff::ff',
    labels: { team: 'platform' },
    serverType: {
      name: 'cx22',
      description: '',
      cores: 2,
      memoryMb: 4096n,
      diskGb: 40n,
    },
    traffic: {
      outgoingBytes: 0n,
      ingoingBytes: 0n,
      includedBytes: 1_000_000_000n,
    },
  }),
]

describe('parseLabelFilter', () => {
  it('parses key only and key=value', () => {
    expect(parseLabelFilter('env')).toEqual({ labelKey: 'env', labelValue: '' })
    expect(parseLabelFilter(' env=prod ')).toEqual({
      labelKey: 'env',
      labelValue: 'prod',
    })
    expect(parseLabelFilter('')).toEqual({ labelKey: '', labelValue: '' })
  })
})

describe('filterServers', () => {
  it('matches name, public IP, private IP, location and label values', () => {
    expect(filterServers(fixtures, { ...base, query: 'web' }).map((s) => s.id)).toEqual(
      ['1']
    )
    expect(filterServers(fixtures, { ...base, query: '159.69' }).map((s) => s.id)).toEqual(
      ['1']
    )
    expect(filterServers(fixtures, { ...base, query: '2a01:4f8:c17' }).map((s) => s.id)).toEqual(
      ['3']
    )
    expect(filterServers(fixtures, { ...base, query: '10.0.1.5' }).map((s) => s.id)).toEqual(
      ['2']
    )
    expect(filterServers(fixtures, { ...base, query: 'nbg1' }).map((s) => s.id)).toEqual(['2'])
    expect(filterServers(fixtures, { ...base, query: 'staging' }).map((s) => s.id)).toEqual(
      ['2']
    )
  })

  it('filters by status', () => {
    expect(filterServers(fixtures, { ...base, status: 'off' }).map((s) => s.id)).toEqual(
      ['2']
    )
    expect(filterServers(fixtures, { ...base, status: 'running' })).toHaveLength(2)
  })

  it('filters by location or datacenter', () => {
    expect(
      filterServers(fixtures, { ...base, location: 'hel' }).map((s) => s.id)
    ).toEqual(['3'])
    expect(
      filterServers(fixtures, { ...base, location: 'dc14' }).map((s) => s.id)
    ).toEqual(['1'])
  })

  it('filters by label key and optional value', () => {
    expect(
      filterServers(fixtures, { ...base, labelKey: 'env', labelValue: 'prod' }).map(
        (s) => s.id
      )
    ).toEqual(['1'])
    expect(
      filterServers(fixtures, { ...base, labelKey: 'env' }).map((s) => s.id)
    ).toEqual(['1', '2'])
    expect(
      filterServers(fixtures, { ...base, labelKey: 'team', labelValue: 'ops' })
    ).toHaveLength(0)
  })

  it('combines filters with AND semantics', () => {
    expect(
      filterServers(fixtures, {
        ...base,
        query: 'db',
        status: 'off',
        location: 'nbg1',
        labelKey: 'env',
        labelValue: 'staging',
      }).map((s) => s.id)
    ).toEqual(['2'])
  })
})

describe('server presentation helpers', () => {
  it('formats server specs from type', () => {
    expect(formatServerSpecs(fixtures[0].serverType)).toBe(
      '2 vCPU · 4 GB RAM · 40 GB disk'
    )
    expect(formatServerSpecs(undefined)).toBe('-')
  })

  it('presents status labels and tones', () => {
    expect(serverStatusPresentation('running')).toEqual({
      label: 'Running',
      tone: 'success',
    })
    expect(serverStatusPresentation('off').tone).toBe('muted')
    expect(serverStatusPresentation('starting').tone).toBe('warning')
  })

  it('classifies traffic quota progress states', () => {
    expect(trafficQuotaState(100, 0)).toBe('none')
    expect(trafficQuotaState(500_000_000, 1_000_000_000)).toBe('ok')
    expect(trafficQuotaState(850_000_000, 1_000_000_000)).toBe('warning')
    expect(trafficQuotaState(1_200_000_000, 1_000_000_000)).toBe('critical')
  })

  it('describes empty list messages', () => {
    expect(emptyServersMessage(0, base)).toMatch(/no servers/i)
    expect(emptyServersMessage(3, { ...base, query: 'nomatch' })).toMatch(/match/i)
  })
})