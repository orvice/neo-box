import { Link } from '@tanstack/react-router'
import {
  useHetznerServers,
  type HetznerServerSummary,
  type ServerListQuery,
} from '@/api/hetzner'
import { Badge } from '@/components/ui/badge'
import { DataTable, type Column } from '@/components/data-table'
import { serverDetailLink } from './links'
import { ProblemAlert } from './list-parts'

const EMPTY_QUERY: ServerListQuery = {
  query: '',
  status: '',
  location: '',
  labelKey: '',
  labelValue: '',
}

/**
 * Placeholder Servers tab (KON-228 replaces with filters and full columns).
 * Rows link via `serverDetailLink` for the server detail route.
 */
export function HetznerServersTab({
  connectionId,
}: {
  connectionId: string
}) {
  const servers = useHetznerServers(connectionId, EMPTY_QUERY)

  const columns: Column<HetznerServerSummary>[] = [
    {
      header: 'Name',
      cell: (s) => (
        <Link
          {...serverDetailLink(connectionId, s.id)}
          className='font-medium hover:underline'
        >
          {s.name}
        </Link>
      ),
    },
    {
      header: 'Status',
      cell: (s) => <Badge variant='outline'>{s.status || '-'}</Badge>,
    },
    {
      header: 'Type',
      cell: (s) => s.serverType?.name || '-',
    },
    {
      header: 'Location',
      cell: (s) => s.location || s.datacenter || '-',
    },
  ]

  if (servers.isError) {
    return <ProblemAlert error={servers.error} />
  }

  return (
    <DataTable
      columns={columns}
      data={servers.data?.servers}
      isLoading={servers.isLoading}
      emptyMessage='No servers in this project.'
    />
  )
}