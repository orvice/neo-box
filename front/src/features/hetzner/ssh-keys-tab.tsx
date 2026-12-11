import {
  useHetznerSSHKeys,
  type HetznerSshKey,
  type ListQuery,
} from '@/api/hetzner'
import { DataTable, type Column } from '@/components/data-table'
import { formatRelativeTime } from './format'
import { ProblemAlert } from './list-parts'

const EMPTY_QUERY: ListQuery = { query: '' }

/** Placeholder SSH Keys tab — KON-229 adds copy-public-key and search. */
export function HetznerSSHKeysTab({
  connectionId,
}: {
  connectionId: string
}) {
  const keys = useHetznerSSHKeys(connectionId, EMPTY_QUERY)

  const columns: Column<HetznerSshKey>[] = [
    { header: 'Name', cell: (k) => k.name },
    {
      header: 'Fingerprint',
      cell: (k) => (
        <span className='font-mono text-xs'>{k.fingerprint || '-'}</span>
      ),
    },
    {
      header: 'Created',
      cell: (k) => formatRelativeTime(k.createdAt),
    },
  ]

  if (keys.isError) {
    return <ProblemAlert error={keys.error} />
  }

  return (
    <DataTable
      columns={columns}
      data={keys.data?.sshKeys}
      isLoading={keys.isLoading}
      emptyMessage='No SSH keys in this project.'
    />
  )
}