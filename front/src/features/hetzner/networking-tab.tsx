import { useState, type ReactNode } from 'react'
import {
  useHetznerFirewalls,
  useHetznerFloatingIPs,
  useHetznerLoadBalancers,
  useHetznerNetworks,
  useHetznerPrimaryIPs,
  type HetznerFloatingIp,
  type HetznerPrimaryIp,
  type ListQuery,
} from '@/api/hetzner'
import { DataTable, type Column } from '@/components/data-table'
import { EmptyState } from '@/components/empty-state'
import { Skeleton } from '@/components/ui/skeleton'
import { formatDnsPtr, formatIpTypeLabel } from './networking'
import { IpAssigneeCell } from './networking-parts-ip'
import {
  FirewallList,
  LoadBalancerList,
  NetworkList,
} from './networking-parts'
import {
  LabelBadges,
  ProblemAlert,
  ResourceSection,
  SearchBox,
} from './list-parts'

function SectionBody({
  isLoading,
  isError,
  error,
  empty,
  emptyMessage,
  children,
}: {
  isLoading: boolean
  isError: boolean
  error: unknown
  empty: boolean
  emptyMessage: string
  children: ReactNode
}) {
  if (isLoading) {
    return (
      <div className='space-y-3'>
        {Array.from({ length: 3 }).map((_, i) => (
          <Skeleton key={i} className='h-24 w-full' />
        ))}
      </div>
    )
  }
  if (isError) return <ProblemAlert error={error} />
  if (empty) return <EmptyState title={emptyMessage} />
  return children
}

export function HetznerNetworkingTab({
  connectionId,
}: {
  connectionId: string
}) {
  const [firewallQuery, setFirewallQuery] = useState('')
  const [networkQuery, setNetworkQuery] = useState('')
  const [lbQuery, setLbQuery] = useState('')
  const [primaryQuery, setPrimaryQuery] = useState('')
  const [floatingQuery, setFloatingQuery] = useState('')

  const q = (query: string): ListQuery => ({ query })

  const firewalls = useHetznerFirewalls(connectionId, q(firewallQuery))
  const networks = useHetznerNetworks(connectionId, q(networkQuery))
  const loadBalancers = useHetznerLoadBalancers(connectionId, q(lbQuery))
  const primaryIps = useHetznerPrimaryIPs(connectionId, q(primaryQuery))
  const floatingIps = useHetznerFloatingIPs(connectionId, q(floatingQuery))

  const primaryColumns: Column<HetznerPrimaryIp>[] = [
    { header: 'Name', cell: (ip) => ip.name || '—' },
    {
      header: 'IP address',
      cell: (ip) => <span className='font-mono text-xs'>{ip.ip || '—'}</span>,
    },
    {
      header: 'Type',
      cell: (ip) => formatIpTypeLabel(ip.type),
    },
    { header: 'Datacenter', cell: (ip) => ip.datacenter || '—' },
    {
      header: 'Assignee',
      cell: (ip) => (
        <IpAssigneeCell serverId={ip.serverId} serverName={ip.serverName} />
      ),
    },
    {
      header: 'Reverse DNS',
      cell: (ip) => (
        <span className='font-mono text-xs break-all'>
          {formatDnsPtr(ip.dnsPtr)}
        </span>
      ),
    },
    {
      header: 'Auto-delete',
      cell: (ip) => (ip.autoDelete ? 'Yes' : 'No'),
    },
    {
      header: 'Labels',
      cell: (ip) => <LabelBadges labels={ip.labels} />,
    },
  ]

  const floatingColumns: Column<HetznerFloatingIp>[] = [
    { header: 'Name', cell: (ip) => ip.name || '—' },
    {
      header: 'IP address',
      cell: (ip) => <span className='font-mono text-xs'>{ip.ip || '—'}</span>,
    },
    {
      header: 'Type',
      cell: (ip) => formatIpTypeLabel(ip.type),
    },
    { header: 'Home location', cell: (ip) => ip.homeLocation || '—' },
    {
      header: 'Assignee',
      cell: (ip) => (
        <IpAssigneeCell serverId={ip.serverId} serverName={ip.serverName} />
      ),
    },
    {
      header: 'Reverse DNS',
      cell: (ip) => (
        <span className='font-mono text-xs break-all'>
          {formatDnsPtr(ip.dnsPtr)}
        </span>
      ),
    },
    {
      header: 'Labels',
      cell: (ip) => <LabelBadges labels={ip.labels} />,
    },
  ]

  return (
    <div className='space-y-10'>
      <ResourceSection
        title='Firewalls'
        description='Inbound and outbound rules and what they apply to. Edit rules and targets with a Read & Write token.'
        action={
          <SearchBox
            value={firewallQuery}
            onChange={setFirewallQuery}
            placeholder='Search firewalls'
          />
        }
      >
        <SectionBody
          isLoading={firewalls.isLoading}
          isError={firewalls.isError}
          error={firewalls.error}
          empty={!firewalls.data?.firewalls.length}
          emptyMessage='No firewalls in this project.'
        >
          <FirewallList
            connectionId={connectionId}
            firewalls={firewalls.data?.firewalls ?? []}
          />
        </SectionBody>
      </ResourceSection>

      <ResourceSection
        title='Private networks'
        description='IP ranges, subnets, routes, and attached servers.'
        action={
          <SearchBox
            value={networkQuery}
            onChange={setNetworkQuery}
            placeholder='Search networks'
          />
        }
      >
        <SectionBody
          isLoading={networks.isLoading}
          isError={networks.isError}
          error={networks.error}
          empty={!networks.data?.networks.length}
          emptyMessage='No private networks in this project.'
        >
          <NetworkList networks={networks.data?.networks ?? []} />
        </SectionBody>
      </ResourceSection>

      <ResourceSection
        title='Load balancers'
        description='Services, target health, and traffic quota usage.'
        action={
          <SearchBox
            value={lbQuery}
            onChange={setLbQuery}
            placeholder='Search load balancers'
          />
        }
      >
        <SectionBody
          isLoading={loadBalancers.isLoading}
          isError={loadBalancers.isError}
          error={loadBalancers.error}
          empty={!loadBalancers.data?.loadBalancers.length}
          emptyMessage='No load balancers in this project.'
        >
          <LoadBalancerList
            loadBalancers={loadBalancers.data?.loadBalancers ?? []}
          />
        </SectionBody>
      </ResourceSection>

      <ResourceSection
        title='Primary IPs'
        description='Dedicated public IPv4/IPv6 addresses billed separately from servers.'
        action={
          <SearchBox
            value={primaryQuery}
            onChange={setPrimaryQuery}
            placeholder='Search primary IPs'
          />
        }
      >
        {primaryIps.isError ? (
          <ProblemAlert error={primaryIps.error} />
        ) : (
          <DataTable
            columns={primaryColumns}
            data={primaryIps.data?.primaryIps}
            isLoading={primaryIps.isLoading}
            emptyMessage='No primary IPs in this project.'
          />
        )}
      </ResourceSection>

      <ResourceSection
        title='Floating IPs'
        description='Relocatable public addresses — unattached IPs still incur monthly cost.'
        action={
          <SearchBox
            value={floatingQuery}
            onChange={setFloatingQuery}
            placeholder='Search floating IPs'
          />
        }
      >
        {floatingIps.isError ? (
          <ProblemAlert error={floatingIps.error} />
        ) : (
          <DataTable
            columns={floatingColumns}
            data={floatingIps.data?.floatingIps}
            isLoading={floatingIps.isLoading}
            emptyMessage='No floating IPs in this project.'
          />
        )}
      </ResourceSection>
    </div>
  )
}