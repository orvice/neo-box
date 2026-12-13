import { getRouteApi, Link } from '@tanstack/react-router'
import { ChevronLeft } from 'lucide-react'
import { useConnection } from '@/api/connections'
import { useHetznerServer } from '@/api/hetzner'
import { Page, PageHeader, PageScroll } from '@/components/common/page-parts'
import { Skeleton } from '@/components/ui/skeleton'
import { ProblemAlert, RefreshButton } from './list-parts'
import { ServerActionsCard } from './server-actions'
import { ServerMetricsCharts } from './server-metrics-charts'
import { SnapshotPolicyCard } from './snapshot-policy'
import {
  ServerAddressesCard,
  ServerLabelsCard,
  ServerLinkedResourcesCard,
  ServerSpecsCard,
  ServerTrafficCard,
} from './server-detail-parts'

const route = getRouteApi(
  '/_authenticated/connections/$connectionId/servers/$serverId'
)

export function HetznerServerPage() {
  const { connectionId, serverId } = route.useParams()
  const connection = useConnection(connectionId)
  const detail = useHetznerServer(connectionId, serverId)
  const server = detail.data?.server?.server

  return (
    <Page>
      <PageHeader
        breadcrumb={
          <Link
            to='/connections/$connectionId'
            params={{ connectionId }}
            className='inline-flex items-center gap-1'
          >
            <ChevronLeft className='h-3 w-3' />{' '}
            {connection.data?.name ?? 'Connection'}
          </Link>
        }
        title={server?.name ?? `Server ${serverId}`}
        subtitle={
          server
            ? `${server.status} · ${server.serverType?.name ?? 'Server'} · ${server.location || '—'}`
            : 'Live server details and metrics from Hetzner Cloud'
        }
        actions={<RefreshButton connectionId={connectionId} />}
      />
      <PageScroll>
        {detail.isLoading ? (
          <div className='space-y-4'>
            <Skeleton className='h-40' />
            <Skeleton className='h-64' />
          </div>
        ) : detail.error ? (
          <ProblemAlert error={detail.error} />
        ) : !server ? (
          <p className='text-sm text-muted-foreground'>Server not found.</p>
        ) : (
          <div className='space-y-6'>
            <ServerSpecsCard
              server={server}
              createdAt={detail.data?.server?.createdAt}
            />
            <div className='grid gap-4 lg:grid-cols-2'>
              <ServerActionsCard connectionId={connectionId} server={server} />
              <SnapshotPolicyCard connectionId={connectionId} server={server} />
            </div>
            <div className='grid gap-4 lg:grid-cols-2'>
              <ServerAddressesCard server={server} />
              <ServerTrafficCard server={server} />
            </div>
            <ServerLabelsCard server={server} />
            <ServerLinkedResourcesCard
              connectionId={connectionId}
              server={server}
            />
            <ServerMetricsCharts connectionId={connectionId} serverId={serverId} />
          </div>
        )}
      </PageScroll>
    </Page>
  )
}