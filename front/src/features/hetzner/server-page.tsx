import { getRouteApi, Link } from '@tanstack/react-router'
import { ChevronLeft } from 'lucide-react'
import { useConnection } from '@/api/connections'
import { Page, PageHeader, PageScroll } from '@/components/common/page-parts'
import { RefreshButton } from './list-parts'

const route = getRouteApi(
  '/_authenticated/connections/$connectionId/servers/$serverId'
)

/**
 * Placeholder server detail page — KON-228 adds specs, metrics charts, and
 * linked resources.
 */
export function HetznerServerPage() {
  const { connectionId, serverId } = route.useParams()
  const connection = useConnection(connectionId)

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
        title={`Server ${serverId}`}
        subtitle='Detailed server view and metrics — coming soon.'
        actions={<RefreshButton connectionId={connectionId} />}
      />
      <PageScroll>
        <p className='text-sm text-muted-foreground'>
          KON-228 will replace this placeholder with live server details and
          CPU, disk, and network charts.
        </p>
      </PageScroll>
    </Page>
  )
}