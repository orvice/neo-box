import {
  HetznerFirewallDirection,
  HetznerIpType,
  HetznerLoadBalancerHealthStatus,
  type HetznerFirewallAppliedTo,
  type HetznerFirewallRule,
  type HetznerLoadBalancerService,
  type HetznerLoadBalancerTarget,
  type HetznerNetworkRoute,
  type HetznerNetworkSubnet,
} from '@/gen/neobox/v1/hetzner_pb'

export function firewallDirectionLabel(direction: HetznerFirewallDirection) {
  switch (direction) {
    case HetznerFirewallDirection.INBOUND:
      return 'Inbound'
    case HetznerFirewallDirection.OUTBOUND:
      return 'Outbound'
    default:
      return '—'
  }
}

export type FirewallRuleView = {
  direction: string
  protocol: string
  port: string
  cidrs: string
  description: string
}

function firewallRuleCidrs(rule: HetznerFirewallRule) {
  const ips =
    rule.direction === HetznerFirewallDirection.OUTBOUND
      ? rule.destinationIps
      : rule.sourceIps
  if (ips.length === 0) return 'any'
  return ips.join(', ')
}

export function presentFirewallRule(rule: HetznerFirewallRule): FirewallRuleView {
  return {
    direction: firewallDirectionLabel(rule.direction),
    protocol: rule.protocol || '—',
    port: rule.port || '—',
    cidrs: firewallRuleCidrs(rule),
    description: rule.description || '—',
  }
}

export function summarizeFirewallApplied(applied: HetznerFirewallAppliedTo | undefined) {
  if (!applied) return 'Nothing applied'
  const parts: string[] = []
  const serverCount = applied.serverIds.length
  if (serverCount > 0) {
    parts.push(`${serverCount} server${serverCount === 1 ? '' : 's'}`)
  }
  const selectors = applied.labelSelectors
    .map((s) => s.selector)
    .filter(Boolean)
  if (selectors.length === 1) {
    parts.push(`Label selector: ${selectors[0]}`)
  } else if (selectors.length > 1) {
    parts.push(`${selectors.length} label selectors`)
  }
  if (parts.length === 0) return 'Nothing applied'
  return parts.join('; ')
}

export function formatNetworkSubnetSummary(subnet: HetznerNetworkSubnet) {
  const parts = [subnet.type, subnet.ipRange].filter(Boolean)
  if (subnet.networkZone) parts.push(subnet.networkZone)
  if (subnet.gateway) parts.push(`gw ${subnet.gateway}`)
  return parts.join(' · ')
}

export function formatNetworkRouteSummary(route: HetznerNetworkRoute) {
  const dest = route.destination || '—'
  const gw = route.gateway || '—'
  return `${dest} via ${gw}`
}

export function formatLoadBalancerServiceSummary(
  service: HetznerLoadBalancerService
) {
  const proto = service.protocol || '—'
  const listen =
    service.listenPort > 0 ? `${proto} ${service.listenPort}` : proto
  const dest =
    service.destinationPort > 0 ? `→${service.destinationPort}` : ''
  const extras: string[] = []
  if (service.httpRedirectHttps) extras.push('HTTPS redirect')
  if (service.proxyprotocol) extras.push('PROXY protocol')
  const base = `${listen}${dest}`
  return [base, ...extras].filter(Boolean).join(' · ')
}

export function loadBalancerHealthLabel(
  status: HetznerLoadBalancerHealthStatus
) {
  switch (status) {
    case HetznerLoadBalancerHealthStatus.HEALTHY:
      return 'Healthy'
    case HetznerLoadBalancerHealthStatus.UNHEALTHY:
      return 'Unhealthy'
    case HetznerLoadBalancerHealthStatus.UNKNOWN:
      return 'Unknown'
    default:
      return '—'
  }
}

export function formatLoadBalancerTargetSummary(
  target: HetznerLoadBalancerTarget
) {
  if (target.labelSelector) {
    return `Label selector ${target.labelSelector}`
  }
  if (target.ip) {
    return `IP ${target.ip}`
  }
  if (target.serverId) {
    return `Server ${target.serverId}`
  }
  return target.type || '—'
}

export function formatLoadBalancerIps(
  ipv4: string[],
  ipv6: string[],
  privateIps: string[] = []
) {
  const publicIps = [...ipv4, ...ipv6]
  const parts: string[] = []
  if (publicIps.length > 0) {
    parts.push(publicIps.join(', '))
  }
  if (privateIps.length > 0) {
    parts.push(`private ${privateIps.join(', ')}`)
  }
  return parts.length > 0 ? parts.join(' · ') : '—'
}

export function formatIpTypeLabel(type: HetznerIpType) {
  switch (type) {
    case HetznerIpType.IPV4:
      return 'IPv4'
    case HetznerIpType.IPV6:
      return 'IPv6'
    default:
      return '—'
  }
}

export type IpAssigneeSummary = {
  label: string
  unattached: boolean
}

export function ipAssigneeSummary(
  serverId: string,
  serverName: string
): IpAssigneeSummary {
  if (!serverId) {
    return { label: 'Unattached', unattached: true }
  }
  return { label: serverName || serverId, unattached: false }
}

export function formatDnsPtr(dnsPtr: string) {
  return dnsPtr || '—'
}