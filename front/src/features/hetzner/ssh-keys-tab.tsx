import { useState } from 'react'
import { Copy, Plus, Trash2 } from 'lucide-react'
import {
  useHetznerChanges,
  useHetznerSSHKeys,
  type HetznerSshKey,
  type ListQuery,
} from '@/api/hetzner'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { Field } from '@/features/cloudflare/manage-dialogs'
import { DataTable, type Column } from '@/components/data-table'
import { announceResult } from './announce'
import { HetznerConfirmDialog, HetznerFormDialog } from './change-dialogs'
import { copyToClipboard } from './clipboard'
import { formatRelativeTime } from './format'
import { LabelBadges, ProblemAlert, SearchBox } from './list-parts'
import {
  checkLabelsText,
  checkSshKeyName,
  checkSshPublicKey,
  parseLabels,
} from './manage'
import { formatSshFingerprint } from './ssh-keys'

export function HetznerSSHKeysTab({
  connectionId,
}: {
  connectionId: string
}) {
  const [query, setQuery] = useState('')
  const [adding, setAdding] = useState(false)
  const [deleting, setDeleting] = useState<HetznerSshKey>()
  const changes = useHetznerChanges(connectionId)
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
    {
      header: 'Actions',
      cell: (k) => (
        <Button
          type='button'
          size='sm'
          variant='outline'
          onClick={() => setDeleting(k)}
          aria-label={`Delete SSH key ${k.name}`}
        >
          <Trash2 className='h-4 w-4' />
          Delete
        </Button>
      ),
    },
  ]

  if (keys.isError) {
    return <ProblemAlert error={keys.error} />
  }

  return (
    <div className='space-y-4'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <Button onClick={() => setAdding(true)}>
          <Plus className='h-4 w-4' /> Add SSH key
        </Button>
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
      {adding && (
        <AddKeyDialog
          onClose={() => setAdding(false)}
          create={async (v) => {
            const r = await changes.createSshKey.mutateAsync(v)
            announceResult(r, `SSH key ${v.name} added.`)
          }}
        />
      )}
      {deleting && (
        <HetznerConfirmDialog
          title={`Delete SSH key ${deleting.name}?`}
          description='Servers created later can no longer use this key. Servers that already have it keep it in their authorized_keys.'
          confirmLabel='Delete SSH key'
          what='SSH keys'
          run={async () => {
            const r = await changes.deleteSshKey.mutateAsync({
              sshKeyId: deleting.id,
            })
            announceResult(r, `SSH key ${deleting.name} deleted.`)
          }}
          onClose={() => setDeleting(undefined)}
        />
      )}
    </div>
  )
}

function AddKeyDialog({
  create,
  onClose,
}: {
  create: (v: {
    name: string
    publicKey: string
    labels: Record<string, string>
  }) => Promise<void>
  onClose: () => void
}) {
  const [publicKey, setPublicKey] = useState('')
  return (
    <HetznerFormDialog
      title='Add SSH key'
      description='Paste a public key (the .pub file). Hetzner only stores public keys; Neo Box keeps nothing but its fingerprint in the operation log.'
      submitLabel='Add key'
      pendingLabel='Adding…'
      what='SSH keys'
      fields={[
        { name: 'name', label: 'Name', check: checkSshKeyName },
        {
          name: 'labels',
          label: 'Labels',
          placeholder: 'owner=me, env=prod',
          hint: 'Optional, comma separated key=value pairs.',
          mono: true,
          check: checkLabelsText,
        },
      ]}
      run={async ({ text }) => {
        const problem = checkSshPublicKey(publicKey)
        if (problem) throw new Error(problem)
        const labels = parseLabels(text.labels)
        if (!labels.ok) throw new Error(labels.error)
        await create({
          name: text.name,
          publicKey: publicKey.trim(),
          labels: labels.labels,
        })
      }}
      onClose={onClose}
    >
      <Field label='Public key' id='ssh-public-key'>
        <Textarea
          id='ssh-public-key'
          value={publicKey}
          onChange={(e) => setPublicKey(e.target.value)}
          placeholder='ssh-ed25519 AAAA… user@host'
          className='font-mono text-xs'
          rows={4}
          autoComplete='off'
          spellCheck={false}
        />
      </Field>
    </HetznerFormDialog>
  )
}
