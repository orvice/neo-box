import { create } from '@bufbuild/protobuf'
import { describe, expect, it } from 'vitest'
import {
  HetznerFirewallAppliedToSchema,
  HetznerFirewallDirection,
  HetznerFirewallLabelSelectorSchema,
  HetznerFirewallRuleSchema,
  HetznerIpType,
  HetznerLoadBalancerHealthStatus,
  HetznerLoadBalancerServiceSchema,
  HetznerLoadBalancerTargetSchema,
  HetznerNetworkRouteSchema,
  HetznerNetworkSubnetSchema,
} from '@/gen/neobox/v1/hetzner_pb'
import {
  firewallDirectionLabel,
  formatDnsPtr,
  formatIpTypeLabel,
  formatLoadBalancerIps,
  formatLoadBalancerServiceSummary,
  formatLoadBalancerTargetSummary,
  formatNetworkRouteSummary,
  formatNetworkSubnetSummary,
  ipAssigneeSummary,
  loadBalancerHealthLabel,
  presentFirewallRule,
  summarizeFirewallApplied,
} from './networking'

function rule(
  init: Parameters<typeof create<typeof HetznerFirewallRuleSchema>>[1] = {}
) {
  return create(HetznerFirewallRuleSchema, {
    direction: HetznerFirewallDirection.INBOUND,
    protocol: 'tcp',
    port: '80',
    sourceIps: ['0.0.0.0/0'],
    destinationIps: [],
    description: '',
    ...init,
  })
}

describe('presentFirewallRule', () => {
  it('uses source CIDRs for inbound rules', () => {
    const view = presentFirewallRule(
      rule({
        direction: HetznerFirewallDirection.INBOUND,
        sourceIps: ['203.0.113.0/24'],
        description: 'HTTP',
      })
    )
    expect(view).toEqual({
      direction: 'Inbound',
      protocol: 'tcp',
      port: '80',
      cidrs: '203.0.113.0/24',
      description: 'HTTP',
    })
  })

  it('uses destination CIDRs for outbound rules', () => {
    const view = presentFirewallRule(
      rule({
        direction: HetznerFirewallDirection.OUTBOUND,
        destinationIps: ['::/0'],
        sourceIps: [],
        port: '',
        protocol: 'icmp',
      })
    )
    expect(view.cidrs).toBe('::/0')
    expect(view.port).toBe('—')
    expect(view.direction).toBe('Outbound')
  })

  it('shows any when no CIDRs are set', () => {
    expect(presentFirewallRule(rule({ sourceIps: [] })).cidrs).toBe('any')
  })
})

describe('firewallDirectionLabel', () => {
  it('maps enum values', () => {
    expect(firewallDirectionLabel(HetznerFirewallDirection.INBOUND)).toBe(
      'Inbound'
    )
    expect(firewallDirectionLabel(HetznerFirewallDirection.OUTBOUND)).toBe(
      'Outbound'
    )
  })
})

describe('summarizeFirewallApplied', () => {
  it('describes servers and label selectors', () => {
    const applied = create(HetznerFirewallAppliedToSchema, {
      serverIds: ['1', '2'],
      labelSelectors: [
        create(HetznerFirewallLabelSelectorSchema, { selector: 'env=prod' }),
      ],
    })
    expect(summarizeFirewallApplied(applied)).toBe(
      '2 servers; Label selector: env=prod'
    )
  })

  it('returns nothing when empty', () => {
    expect(summarizeFirewallApplied(undefined)).toBe('Nothing applied')
    expect(
      summarizeFirewallApplied(
        create(HetznerFirewallAppliedToSchema, {
          serverIds: [],
          labelSelectors: [],
        })
      )
    ).toBe('Nothing applied')
  })
})

describe('formatNetworkSubnetSummary', () => {
  it('summarizes type, range, zone, and gateway', () => {
    const subnet = create(HetznerNetworkSubnetSchema, {
      type: 'cloud',
      ipRange: '10.0.0.0/16',
      networkZone: 'eu-central',
      gateway: '10.0.0.1',
    })
    expect(formatNetworkSubnetSummary(subnet)).toBe(
      'cloud · 10.0.0.0/16 · eu-central · gw 10.0.0.1'
    )
  })
})

describe('formatNetworkRouteSummary', () => {
  it('formats destination via gateway', () => {
    const route = create(HetznerNetworkRouteSchema, {
      destination: '0.0.0.0/0',
      gateway: '10.0.0.1',
    })
    expect(formatNetworkRouteSummary(route)).toBe('0.0.0.0/0 via 10.0.0.1')
  })
})

describe('formatLoadBalancerServiceSummary', () => {
  it('describes listen and destination ports', () => {
    const svc = create(HetznerLoadBalancerServiceSchema, {
      protocol: 'tcp',
      listenPort: 443,
      destinationPort: 443,
      proxyprotocol: false,
      httpRedirectHttps: true,
    })
    expect(formatLoadBalancerServiceSummary(svc)).toBe(
      'tcp 443→443 · HTTPS redirect'
    )
  })
})

describe('formatLoadBalancerTargetSummary', () => {
  it('labels server, selector, and IP targets', () => {
    const server = create(HetznerLoadBalancerTargetSchema, {
      type: 'server',
      serverId: 'srv-1',
      labelSelector: '',
      ip: '',
      healthStatus: HetznerLoadBalancerHealthStatus.HEALTHY,
    })
    expect(formatLoadBalancerTargetSummary(server)).toBe('Server srv-1')

    expect(
      formatLoadBalancerTargetSummary({
        ...server,
        type: 'label_selector',
        serverId: '',
        labelSelector: 'role=web',
      })
    ).toBe('Label selector role=web')

    expect(
      formatLoadBalancerTargetSummary({
        ...server,
        type: 'ip',
        serverId: '',
        ip: '203.0.113.10',
      })
    ).toBe('IP 203.0.113.10')
  })
})

describe('loadBalancerHealthLabel', () => {
  it('maps health status', () => {
    expect(loadBalancerHealthLabel(HetznerLoadBalancerHealthStatus.HEALTHY)).toBe(
      'Healthy'
    )
    expect(
      loadBalancerHealthLabel(HetznerLoadBalancerHealthStatus.UNHEALTHY)
    ).toBe('Unhealthy')
  })
})

describe('formatLoadBalancerIps', () => {
  it('joins public addresses', () => {
    expect(formatLoadBalancerIps(['203.0.113.1'], ['2001:db8::1'])).toBe(
      '203.0.113.1, 2001:db8::1'
    )
    expect(
      formatLoadBalancerIps(['203.0.113.1'], [], ['10.0.0.2'])
    ).toBe('203.0.113.1 · private 10.0.0.2')
    expect(formatLoadBalancerIps([], [])).toBe('—')
  })
})

describe('formatIpTypeLabel', () => {
  it('labels IPv4 and IPv6', () => {
    expect(formatIpTypeLabel(HetznerIpType.IPV4)).toBe('IPv4')
    expect(formatIpTypeLabel(HetznerIpType.IPV6)).toBe('IPv6')
  })
})

describe('ipAssigneeSummary', () => {
  it('detects unattached IPs', () => {
    expect(ipAssigneeSummary('', '')).toEqual({
      label: 'Unattached',
      unattached: true,
    })
    expect(ipAssigneeSummary('srv-3', 'edge')).toEqual({
      label: 'edge',
      unattached: false,
    })
  })
})

describe('formatDnsPtr', () => {
  it('returns dash for empty rDNS', () => {
    expect(formatDnsPtr('')).toBe('—')
    expect(formatDnsPtr('host.example.com')).toBe('host.example.com')
  })
})