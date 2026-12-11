import {
  useHetznerFirewalls,
  type HetznerFirewall,
  type ListQuery,
} from '@/api/hetzner'
import { DataTable, type Column } from '@/components/data-table'
import { ProblemAlert } from './list-parts'

const EMPTY_QUERY: ListQuery = { query: '' }

/** Placeholder Networking tab — KON-229 implements full networking views. */
export function HetznerNetworkingTab({
  connectionId,
}: {
  connectionId: string
}) {
  const firewalls = useHetznerFirewalls(connectionId, EMPTY_QUERY)

  const columns: Column<HetznerFirewall>[] = [
    { header: 'Name', cell: (f) => f.name },
    {
      header: 'Rules',
      cell: (f) => f.rules.length.toLocaleString(),
    },
  ]

  if (firewalls.isError) {
    return <ProblemAlert error={firewalls.error} />
  }

  return (
    <div className='space-y-4'>
      <p className='text-sm text-muted-foreground'>
        Firewalls preview — networks, load balancers and IPs coming in a
        follow-up.
      </p>
      <DataTable
        columns={columns}
        data={firewalls.data?.firewalls}
        isLoading={firewalls.isLoading}
        emptyMessage='No firewalls in this project.'
      />
    </div>
  )
}