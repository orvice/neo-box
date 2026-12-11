import { useState } from 'react'
import { Copy } from 'lucide-react'
import {
  useHetznerSSHKeys,
  type HetznerSshKey,
  type ListQuery,
} from '@/api/hetzner'
import { Button } from '@/components/ui/button'
import { DataTable, type Column } from '@/components/data-table'
import { copyToClipboard } from './clipboard'
import { formatRelativeTime } from './format'
import { LabelBadges, ProblemAlert, SearchBox } from './list-parts'
import { formatSshFingerprint } from './ssh-keys'

export function HetznerSSHKeysTab({
  connectionId,
}: {
  connectionId: string
}) {
  const [query, setQuery] = useState('')
  const listQ: ListQuery = { query }
  const keys = useHetznerSSHKeys(connectionId, listQ)

  const columns: Column<HetznerSshKey>[] = [
    { header: 'Name', cell: (k) => k.name },
    {
      header: 'Fingerprint',
      cell: (k) => (
        <span className='font-mono text-xs'>
          {formatSshFingerprint(k.fingerprint)}
        </span>
      ),
    },
    {
      header: 'Labels',
      cell: (k) => <LabelBadges labels={k.labels} />,
    },
    {
      header: 'Created',
      cell: (k) => formatRelativeTime(k.createdAt),
    },
    {
      header: 'Public key',
      cell: (k) => (
        <Button
          type='button'
          size='sm'
          variant='outline'
          disabled={!k.publicKey}
          onClick={() => void copyToClipboard(k.publicKey)}
          aria-label={`Copy public key for ${k.name}`}
        >
          <Copy className='h-4 w-4' />
          Copy
        </Button>
      ),
    },
  ]

  if (keys.isError) {
    return <ProblemAlert error={keys.error} />
  }

  return (
    <div className='space-y-4'>
      <div className='flex justify-end'>
        <SearchBox
          value={query}
          onChange={setQuery}
          placeholder='Search SSH keys'
        />
      </div>
      <DataTable
        columns={columns}
        data={keys.data?.sshKeys}
        isLoading={keys.isLoading}
        emptyMessage='No SSH keys in this project.'
      />
    </div>
  )
}