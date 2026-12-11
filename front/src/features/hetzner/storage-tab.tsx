import {
  useHetznerVolumes,
  type HetznerVolume,
  type ListQuery,
} from '@/api/hetzner'
import { DataTable, type Column } from '@/components/data-table'
import { ProblemAlert } from './list-parts'

const EMPTY_QUERY: ListQuery = { query: '' }

/** Placeholder Storage tab — KON-229 implements volumes and images. */
export function HetznerStorageTab({
  connectionId,
}: {
  connectionId: string
}) {
  const volumes = useHetznerVolumes(connectionId, EMPTY_QUERY)

  const columns: Column<HetznerVolume>[] = [
    { header: 'Name', cell: (v) => v.name },
    {
      header: 'Size',
      cell: (v) => `${v.sizeGb} GB`,
    },
    { header: 'Location', cell: (v) => v.location || '-' },
    { header: 'Status', cell: (v) => v.status || '-' },
  ]

  if (volumes.isError) {
    return <ProblemAlert error={volumes.error} />
  }

  return (
    <div className='space-y-4'>
      <p className='text-sm text-muted-foreground'>
        Volumes preview — snapshots and backups will be added in a follow-up.
      </p>
      <DataTable
        columns={columns}
        data={volumes.data?.volumes}
        isLoading={volumes.isLoading}
        emptyMessage='No volumes in this project.'
      />
    </div>
  )
}