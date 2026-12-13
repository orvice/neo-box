import { useState } from 'react'
import {
  HetznerLoadBalancerHealthStatus,
  type HetznerFirewall,
  type HetznerLoadBalancer,
  type HetznerNetwork,
} from '@/api/hetzner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { DataTable, type Column } from '@/components/data-table'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { FirewallRulesDialog, FirewallTargetsDialog } from './firewall-editor'
import { trafficQuotaLabel } from './format'
import { LabelBadges } from './list-parts'
import {
  formatLoadBalancerIps,
  formatLoadBalancerServiceSummary,
  formatLoadBalancerTargetSummary,
  formatNetworkRouteSummary,
  formatNetworkSubnetSummary,
  loadBalancerHealthLabel,
  presentFirewallRule,
  summarizeFirewallApplied,
} from './networking'

export function FirewallList({
  connectionId,
  firewalls,
}: {
  connectionId: string
  firewalls: HetznerFirewall[]
}) {
  const [dialog, setDialog] = useState<{
    kind: 'rules' | 'targets'
    id: string
  }>()
  if (firewalls.length === 0) {
    return null
  }
  const open = firewalls.find((f) => f.id === dialog?.id)
  return (
    <ul className='space-y-4'>
      {firewalls.map((fw) => (
        <li key={fw.id}>
          <Card>
            <CardHeader className='pb-3'>
              <div className='flex flex-wrap items-start justify-between gap-2'>
                <div>
                  <CardTitle className='text-base'>{fw.name}</CardTitle>
                  <CardDescription>
                    Applied to: {summarizeFirewallApplied(fw.appliedTo)}
                  </CardDescription>
                </div>
                <LabelBadges labels={fw.labels} />
              </div>
              <div className='flex flex-wrap gap-2 pt-2'>
                <Button
                  size='sm'
                  variant='outline'
                  onClick={() => setDialog({ kind: 'rules', id: fw.id })}
                >
                  Edit rules
                </Button>
                <Button
                  size='sm'
                  variant='outline'
                  onClick={() => setDialog({ kind: 'targets', id: fw.id })}
                >
                  Applied to…
                </Button>
              </div>
            </CardHeader>
            <CardContent>
              {fw.rules.length === 0 ? (
                <p className='text-sm text-muted-foreground'>No rules defined.</p>
              ) : (
                <div className='overflow-x-auto rounded-md border'>
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead scope='col'>Direction</TableHead>
                        <TableHead scope='col'>Protocol</TableHead>
                        <TableHead scope='col'>Port</TableHead>
                        <TableHead scope='col'>Peers</TableHead>
                        <TableHead scope='col'>Description</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {fw.rules.map((rule, i) => {
                        const row = presentFirewallRule(rule)
                        return (
                          <TableRow key={i}>
                            <TableCell>{row.direction}</TableCell>
                            <TableCell className='font-mono text-xs'>
                              {row.protocol}
                            </TableCell>
                            <TableCell className='font-mono text-xs'>
                              {row.port}
                            </TableCell>
                            <TableCell className='max-w-xs font-mono text-xs break-words whitespace-normal'>
                              {row.cidrs}
                            </TableCell>
                            <TableCell className='max-w-xs break-words whitespace-normal'>
                              {row.description}
                            </TableCell>
                          </TableRow>
                        )
                      })}
                    </TableBody>
                  </Table>
                </div>
              )}
            </CardContent>
          </Card>
        </li>
      ))}
      {open && dialog?.kind === 'rules' && (
        <FirewallRulesDialog
          connectionId={connectionId}
          firewall={open}
          onClose={() => setDialog(undefined)}
        />
      )}
      {open && dialog?.kind === 'targets' && (
        <FirewallTargetsDialog
          connectionId={connectionId}
          firewall={open}
          onClose={() => setDialog(undefined)}
        />
      )}
    </ul>
  )
}

function networkServerColumns(): Column<HetznerNetwork['servers'][number]>[] {
  return [
    { header: 'Server', cell: (s) => s.name || s.id },
    {
      header: 'Private IP',
      cell: (s) => <span className='font-mono text-xs'>{s.ip || '—'}</span>,
    },
  ]
}

export function NetworkList({ networks }: { networks: HetznerNetwork[] }) {
  if (networks.length === 0) return null
  return (
    <ul className='space-y-4'>
      {networks.map((net) => (
        <li key={net.id}>
          <Card>
            <CardHeader className='pb-3'>
              <div className='flex flex-wrap items-start justify-between gap-2'>
                <div>
                  <CardTitle className='text-base'>{net.name}</CardTitle>
                  <CardDescription>
                    Range {net.ipRange || '—'}
                  </CardDescription>
                </div>
                <LabelBadges labels={net.labels} />
              </div>
            </CardHeader>
            <CardContent className='space-y-4'>
              {net.subnets.length > 0 && (
                <div className='space-y-2'>
                  <h3 className='text-sm font-medium'>Subnets</h3>
                  <ul className='space-y-1'>
                    {net.subnets.map((subnet, i) => (
                      <li key={i} className='font-mono text-xs'>
                        {formatNetworkSubnetSummary(subnet)}
                      </li>
                    ))}
                  </ul>
                </div>
              )}
              {net.routes.length > 0 && (
                <div className='space-y-2'>
                  <h3 className='text-sm font-medium'>Routes</h3>
                  <ul className='space-y-1'>
                    {net.routes.map((route, i) => (
                      <li key={i} className='font-mono text-xs'>
                        {formatNetworkRouteSummary(route)}
                      </li>
                    ))}
                  </ul>
                </div>
              )}
              <div className='space-y-2'>
                <h3 className='text-sm font-medium'>Attached servers</h3>
                <DataTable
                  columns={networkServerColumns()}
                  data={net.servers}
                  isLoading={false}
                  emptyMessage='No servers on this network.'
                />
              </div>
            </CardContent>
          </Card>
        </li>
      ))}
    </ul>
  )
}

function healthVariant(status: HetznerLoadBalancerHealthStatus) {
  switch (status) {
    case HetznerLoadBalancerHealthStatus.HEALTHY:
      return 'default' as const
    case HetznerLoadBalancerHealthStatus.UNHEALTHY:
      return 'destructive' as const
    default:
      return 'outline' as const
  }
}

export function LoadBalancerList({
  loadBalancers,
}: {
  loadBalancers: HetznerLoadBalancer[]
}) {
  if (loadBalancers.length === 0) return null
  return (
    <ul className='space-y-4'>
      {loadBalancers.map((lb) => (
        <li key={lb.id}>
          <Card>
            <CardHeader className='pb-3'>
              <div className='flex flex-wrap items-start justify-between gap-2'>
                <div>
                  <CardTitle className='text-base'>{lb.name}</CardTitle>
                  <CardDescription>
                    {lb.loadBalancerType} · {lb.location} ·{' '}
                    {lb.algorithm.replace(/_/g, ' ')}
                  </CardDescription>
                </div>
                <LabelBadges labels={lb.labels} />
              </div>
            </CardHeader>
            <CardContent className='space-y-4 text-sm'>
              <dl className='grid gap-2 sm:grid-cols-2'>
                <div>
                  <dt className='text-muted-foreground'>IPs</dt>
                  <dd className='font-mono text-xs'>
                    {formatLoadBalancerIps(lb.ipv4, lb.ipv6, lb.privateIps)}
                  </dd>
                </div>
                <div>
                  <dt className='text-muted-foreground'>Traffic quota</dt>
                  <dd>
                    {trafficQuotaLabel(lb.outgoingBytes, lb.includedBytes)}
                  </dd>
                </div>
              </dl>
              {lb.services.length > 0 && (
                <div className='space-y-2'>
                  <h3 className='font-medium'>Services</h3>
                  <ul className='list-disc space-y-1 ps-5 font-mono text-xs'>
                    {lb.services.map((svc, i) => (
                      <li key={i}>{formatLoadBalancerServiceSummary(svc)}</li>
                    ))}
                  </ul>
                </div>
              )}
              {lb.targets.length > 0 && (
                <div className='space-y-2'>
                  <h3 className='font-medium'>Targets</h3>
                  <ul className='space-y-2'>
                    {lb.targets.map((target, i) => (
                      <li
                        key={i}
                        className='flex flex-wrap items-center gap-2 text-xs'
                      >
                        <span className='font-mono'>
                          {formatLoadBalancerTargetSummary(target)}
                        </span>
                        <Badge variant={healthVariant(target.healthStatus)}>
                          {loadBalancerHealthLabel(target.healthStatus)}
                        </Badge>
                      </li>
                    ))}
                  </ul>
                </div>
              )}
            </CardContent>
          </Card>
        </li>
      ))}
    </ul>
  )
}