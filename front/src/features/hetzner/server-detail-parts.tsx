import { Link } from '@tanstack/react-router'
import {
  useHetznerFirewalls,
  useHetznerNetworks,
  useHetznerVolumes,
  type HetznerServerSummary,
} from '@/api/hetzner'
import { formatBytes, formatTime } from '@/lib/format'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { formatRelativeTime, trafficQuotaLabel } from './format'
import {
  formatServerSpecs,
  serverStatusPresentation,
  trafficQuotaState,
} from './servers'
import {
  linkedResourceNamesById,
  resolveLinkedResourceLabel,
} from './linked-resources'

export function ServerStatusBadge({ status }: { status: string }) {
  const { label, tone } = serverStatusPresentation(status)
  return (
    <Badge
      variant='outline'
      className={cn(
        tone === 'success' && 'border-success/40 bg-success-muted text-success-foreground',
        tone === 'warning' &&
          'border-warning/40 bg-warning-muted text-warning-foreground',
        tone === 'danger' &&
          'border-danger/40 bg-danger-muted text-danger-foreground',
        tone === 'muted' && 'text-muted-foreground'
      )}
    >
      {label}
    </Badge>
  )
}

export function ServerTrafficCard({ server }: { server: HetznerServerSummary }) {
  const traffic = server.traffic
  const outgoing = traffic?.outgoingBytes ?? 0n
  const ingoing = traffic?.ingoingBytes ?? 0n
  const included = traffic?.includedBytes ?? 0n
  const state = trafficQuotaState(outgoing, included)
  const pct =
    state === 'none'
      ? null
      : Math.min(100, Math.round((Number(outgoing) / Number(included)) * 100))

  return (
    <Card>
      <CardHeader>
        <CardTitle>Traffic</CardTitle>
        <CardDescription>
          Outgoing traffic counts toward the monthly included quota.
        </CardDescription>
      </CardHeader>
      <CardContent className='space-y-4 text-sm'>
        <dl className='grid gap-3 sm:grid-cols-2'>
          <div>
            <dt className='text-muted-foreground'>Outgoing</dt>
            <dd className='font-medium tabular-nums'>{formatBytes(outgoing)}</dd>
          </div>
          <div>
            <dt className='text-muted-foreground'>Ingoing</dt>
            <dd className='font-medium tabular-nums'>{formatBytes(ingoing)}</dd>
          </div>
          <div className='sm:col-span-2'>
            <dt className='text-muted-foreground'>Included monthly</dt>
            <dd className='font-medium tabular-nums'>
              {Number(included) > 0 ? formatBytes(included) : 'Not reported'}
            </dd>
          </div>
        </dl>
        {state !== 'none' && pct !== null && (
          <div className='space-y-1.5'>
            <div className='flex justify-between text-xs text-muted-foreground'>
              <span>{trafficQuotaLabel(outgoing, included)}</span>
              <span>{pct}%</span>
            </div>
            <div
              className='h-2 overflow-hidden rounded-full bg-primary/15'
              role='progressbar'
              aria-valuemin={0}
              aria-valuemax={100}
              aria-valuenow={pct}
              aria-label='Outgoing traffic vs included monthly quota'
            >
              <div
                className={cn(
                  'h-full rounded-full transition-[width]',
                  state === 'critical' && 'bg-danger',
                  state === 'warning' && 'bg-warning',
                  state === 'ok' && 'bg-primary'
                )}
                style={{ width: `${pct}%` }}
              />
            </div>
          </div>
        )}
      </CardContent>
    </Card>
  )
}

export function ServerSpecsCard({
  server,
  createdAt,
}: {
  server: HetznerServerSummary
  createdAt?: Parameters<typeof formatTime>[0]
}) {
  const image = server.image
  const protection = server.protection
  return (
    <div className='grid gap-4 lg:grid-cols-2'>
      <Card>
        <CardHeader>
          <CardTitle>Hardware</CardTitle>
        </CardHeader>
        <CardContent className='space-y-2 text-sm'>
          <p>{formatServerSpecs(server.serverType)}</p>
          <p className='text-muted-foreground'>
            Type {server.serverType?.name ?? '—'}
            {server.serverType?.description
              ? ` · ${server.serverType.description}`
              : ''}
          </p>
          <p>
            <span className='text-muted-foreground'>Location </span>
            {server.location || '—'}
            {server.datacenter ? ` (${server.datacenter})` : ''}
          </p>
          {createdAt && (
            <p>
              <span className='text-muted-foreground'>Created </span>
              {formatTime(createdAt)}{' '}
              <span className='text-muted-foreground'>
                ({formatRelativeTime(createdAt)})
              </span>
            </p>
          )}
          <p>
            <span className='text-muted-foreground'>Backups </span>
            {server.backupEnabled ? 'Enabled' : 'Off'}
          </p>
        </CardContent>
      </Card>

      <Card>
        <CardHeader>
          <CardTitle>Image & protection</CardTitle>
        </CardHeader>
        <CardContent className='space-y-2 text-sm'>
          {image ? (
            <>
              <p className='font-medium'>{image.name || image.description || image.id}</p>
              <p className='text-muted-foreground'>
                {[image.osFlavor, image.osVersion].filter(Boolean).join(' ') ||
                  '—'}
              </p>
            </>
          ) : (
            <p className='text-muted-foreground'>No image metadata.</p>
          )}
          <ul className='list-inside list-disc text-muted-foreground'>
            <li>
              Delete protection:{' '}
              {protection?.delete ? 'On' : 'Off'}
            </li>
            <li>
              Rebuild protection:{' '}
              {protection?.rebuild ? 'On' : 'Off'}
            </li>
          </ul>
        </CardContent>
      </Card>
    </div>
  )
}

export function ServerAddressesCard({ server }: { server: HetznerServerSummary }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>IP addresses</CardTitle>
      </CardHeader>
      <CardContent className='text-sm'>
        <dl className='grid gap-2'>
          <div className='flex flex-wrap gap-2'>
            <dt className='text-muted-foreground'>IPv4</dt>
            <dd className='font-mono'>{server.ipv4 || '—'}</dd>
          </div>
          <div className='flex flex-wrap gap-2'>
            <dt className='text-muted-foreground'>IPv6</dt>
            <dd className='font-mono break-all'>{server.ipv6 || '—'}</dd>
          </div>
          <div>
            <dt className='text-muted-foreground'>Private</dt>
            <dd className='mt-1 font-mono'>
              {server.privateIps.length
                ? server.privateIps.map((ip) => <div key={ip}>{ip}</div>)
                : '—'}
            </dd>
          </div>
        </dl>
      </CardContent>
    </Card>
  )
}

export function ServerLabelsCard({ server }: { server: HetznerServerSummary }) {
  const entries = Object.entries(server.labels ?? {})
  return (
    <Card>
      <CardHeader>
        <CardTitle>Labels</CardTitle>
      </CardHeader>
      <CardContent>
        {entries.length ? (
          <ul className='flex flex-wrap gap-2'>
            {entries.map(([k, v]) => (
              <li key={k}>
                <Badge variant='secondary' className='font-mono text-xs'>
                  {v ? `${k}=${v}` : k}
                </Badge>
              </li>
            ))}
          </ul>
        ) : (
          <p className='text-sm text-muted-foreground'>No labels on this server.</p>
        )}
      </CardContent>
    </Card>
  )
}

export function ServerLinkedResourcesCard({
  connectionId,
  server,
}: {
  connectionId: string
  server: HetznerServerSummary
}) {
  const listQuery = { query: '' }
  const volumes = useHetznerVolumes(connectionId, listQuery)
  const firewalls = useHetznerFirewalls(connectionId, listQuery)
  const networks = useHetznerNetworks(connectionId, listQuery)

  const volumeNames = linkedResourceNamesById(
    (volumes.data?.volumes ?? []).map((v) => ({ id: v.id, name: v.name }))
  )
  const firewallNames = linkedResourceNamesById(
    (firewalls.data?.firewalls ?? []).map((f) => ({ id: f.id, name: f.name }))
  )
  const networkNames = linkedResourceNamesById(
    (networks.data?.networks ?? []).map((n) => ({ id: n.id, name: n.name }))
  )

  return (
    <Card>
      <CardHeader>
        <CardTitle>Linked resources</CardTitle>
        <CardDescription>
          Volumes, firewalls, and private networks attached in Hetzner Cloud.
        </CardDescription>
      </CardHeader>
      <CardContent className='grid gap-4 text-sm sm:grid-cols-3'>
        <LinkedList
          title='Volumes'
          connectionId={connectionId}
          tabHint='storage'
          ids={server.volumeIds}
          namesById={volumeNames}
        />
        <LinkedList
          title='Firewalls'
          connectionId={connectionId}
          tabHint='networking'
          ids={server.firewallIds}
          namesById={firewallNames}
        />
        <LinkedList
          title='Private networks'
          connectionId={connectionId}
          tabHint='networking'
          ids={server.networkIds}
          namesById={networkNames}
        />
      </CardContent>
    </Card>
  )
}

function LinkedList({
  title,
  connectionId,
  tabHint,
  ids,
  namesById,
}: {
  title: string
  connectionId: string
  tabHint: string
  ids: string[]
  namesById: ReadonlyMap<string, string>
}) {
  return (
    <div>
      <h3 className='mb-2 font-medium'>{title}</h3>
      {ids.length ? (
        <ul className='space-y-1 text-xs'>
          {ids.map((id) => {
            const label = resolveLinkedResourceLabel(id, namesById)
            return (
              <li key={id}>
                <Link
                  to='/connections/$connectionId'
                  params={{ connectionId }}
                  hash={tabHint}
                  className='font-medium text-foreground hover:underline'
                >
                  {label}
                </Link>
                {label !== id && (
                  <span className='ms-1 font-mono text-muted-foreground'>
                    ({id})
                  </span>
                )}
              </li>
            )
          })}
        </ul>
      ) : (
        <p className='text-muted-foreground'>None</p>
      )}
    </div>
  )
}