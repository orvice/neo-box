import { useState } from 'react'
import {
  HetznerImageType,
  useHetznerChanges,
  useHetznerServers,
  useHetznerSnapshotPolicies,
  type HetznerImage,
  type HetznerSnapshotPolicy,
  type HetznerVolume,
} from '@/api/hetzner'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { DataTable, type Column } from '@/components/data-table'
import { Field } from '@/features/cloudflare/manage-dialogs'
import { announceResult } from './announce'
import { HetznerConfirmDialog, HetznerFormDialog } from './change-dialogs'
import { ProblemAlert } from './list-parts'
import { checkVolumeResize, volumeResizeCostHint } from './manage'
import { PolicySummary } from './snapshot-policy'

type VolumeDialog = 'attach' | 'detach' | 'resize'

/** Attach, detach and resize for one volume. */
export function VolumeActions({
  connectionId,
  volume,
}: {
  connectionId: string
  volume: HetznerVolume
}) {
  const changes = useHetznerChanges(connectionId)
  const [dialog, setDialog] = useState<VolumeDialog>()
  const close = () => setDialog(undefined)
  const attached = Boolean(volume.serverId)
  const sizeGb = Number(volume.sizeGb)

  return (
    <div className='flex flex-wrap gap-1'>
      {attached ? (
        <Button size='sm' variant='outline' onClick={() => setDialog('detach')}>
          Detach
        </Button>
      ) : (
        <Button size='sm' variant='outline' onClick={() => setDialog('attach')}>
          Attach
        </Button>
      )}
      <Button size='sm' variant='outline' onClick={() => setDialog('resize')}>
        Resize
      </Button>
      {dialog === 'attach' && (
        <AttachDialog
          connectionId={connectionId}
          volume={volume}
          onClose={close}
        />
      )}
      {dialog === 'detach' && (
        <HetznerConfirmDialog
          title={`Detach ${volume.name}?`}
          description={`The volume is taken away from ${volume.serverName || volume.serverId}. Unmount it in the operating system first: detaching a mounted volume can corrupt its data.`}
          confirmLabel='Detach'
          what='volumes'
          run={async () => {
            const r = await changes.detachVolume.mutateAsync({
              volumeId: volume.id,
            })
            announceResult(r, `${volume.name} detached.`)
          }}
          onClose={close}
        />
      )}
      {dialog === 'resize' && (
        <ResizeDialog
          connectionId={connectionId}
          volume={volume}
          sizeGb={sizeGb}
          onClose={close}
        />
      )}
    </div>
  )
}

function AttachDialog({
  connectionId,
  volume,
  onClose,
}: {
  connectionId: string
  volume: HetznerVolume
  onClose: () => void
}) {
  const changes = useHetznerChanges(connectionId)
  const servers = useHetznerServers(connectionId, {
    query: '',
    status: '',
    location: volume.location,
    labelKey: '',
    labelValue: '',
  })
  const [serverId, setServerId] = useState('')
  return (
    <HetznerFormDialog
      title={`Attach ${volume.name}`}
      description={`A volume can only be attached to a server in its location (${volume.location || 'unknown'}).`}
      submitLabel='Attach'
      pendingLabel='Attaching…'
      what='volumes'
      fields={[]}
      toggles={[
        {
          name: 'automount',
          label: 'Mount automatically',
          hint: 'Hetzner mounts the volume on the server (only for volumes with a filesystem).',
          initial: false,
        },
      ]}
      run={async ({ on }) => {
        if (!serverId) throw new Error('Choose a server.')
        const r = await changes.attachVolume.mutateAsync({
          volumeId: volume.id,
          serverId,
          automount: on.automount,
        })
        announceResult(r, `${volume.name} attached.`)
      }}
      onClose={onClose}
    >
      <Field label='Server' id='attach-server'>
        {servers.isLoading ? (
          <Skeleton className='h-9' />
        ) : (
          <Select value={serverId} onValueChange={setServerId}>
            <SelectTrigger id='attach-server'>
              <SelectValue placeholder='Choose a server' />
            </SelectTrigger>
            <SelectContent>
              {(servers.data?.servers ?? []).map((s) => (
                <SelectItem key={s.id} value={s.id}>
                  {s.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        )}
      </Field>
    </HetznerFormDialog>
  )
}

function ResizeDialog({
  connectionId,
  volume,
  sizeGb,
  onClose,
}: {
  connectionId: string
  volume: HetznerVolume
  sizeGb: number
  onClose: () => void
}) {
  const changes = useHetznerChanges(connectionId)
  return (
    <HetznerFormDialog
      title={`Resize ${volume.name}`}
      description={`Currently ${sizeGb.toLocaleString()} GB. A volume can only grow; the filesystem on it is not resized, so grow it in the operating system afterwards.`}
      submitLabel='Resize'
      pendingLabel='Resizing…'
      what='volumes'
      fields={[
        {
          name: 'size',
          label: 'New size (GB)',
          initial: String(sizeGb),
          check: (v) => checkVolumeResize(sizeGb, v),
          hint: (t) =>
            checkVolumeResize(sizeGb, t.size ?? '')
              ? undefined
              : volumeResizeCostHint(
                  sizeGb,
                  volume.estimatedMonthlyEurNet,
                  Number(t.size)
                ) || undefined,
        },
      ]}
      run={async ({ text }) => {
        const r = await changes.resizeVolume.mutateAsync({
          volumeId: volume.id,
          sizeGb: BigInt(text.size),
        })
        announceResult(r, `${volume.name} resized to ${text.size} GB.`)
      }}
      onClose={onClose}
    />
  )
}

/** Delete for one user-owned snapshot. Backups are managed by Hetzner. */
export function SnapshotActions({
  connectionId,
  image,
}: {
  connectionId: string
  image: HetznerImage
}) {
  const changes = useHetznerChanges(connectionId)
  const [open, setOpen] = useState(false)
  if (image.type !== HetznerImageType.SNAPSHOT) {
    return (
      <span className='text-xs text-muted-foreground'>
        Managed with server backups
      </span>
    )
  }
  const label = image.description || image.name || image.id
  return (
    <>
      <Button size='sm' variant='outline' onClick={() => setOpen(true)}>
        Delete
      </Button>
      {open && (
        <HetznerConfirmDialog
          title={`Delete snapshot ${label}?`}
          description='The snapshot is deleted for good and cannot be recovered. Servers created from it are not affected.'
          confirmLabel='Delete snapshot'
          what='snapshots'
          run={async () => {
            const r = await changes.deleteSnapshot.mutateAsync({
              imageId: image.id,
            })
            announceResult(r, 'Snapshot deleted.')
          }}
          onClose={() => setOpen(false)}
        />
      )}
    </>
  )
}

/** Every scheduled-snapshot policy of the project, with the server it is for. */
export function SnapshotPoliciesTable({
  connectionId,
}: {
  connectionId: string
}) {
  const policies = useHetznerSnapshotPolicies(connectionId)
  const servers = useHetznerServers(connectionId, {
    query: '',
    status: '',
    location: '',
    labelKey: '',
    labelValue: '',
  })
  const names = Object.fromEntries(
    (servers.data?.servers ?? []).map((s) => [s.id, s.name])
  )
  const columns: Column<HetznerSnapshotPolicy>[] = [
    {
      header: 'Server',
      cell: (p) => names[p.serverId] ?? `#${p.serverId}`,
    },
    { header: 'Schedule', cell: (p) => <PolicySummary policy={p} /> },
  ]
  if (policies.isError) return <ProblemAlert error={policies.error} />
  return (
    <DataTable
      columns={columns}
      data={policies.data}
      isLoading={policies.isLoading}
      emptyMessage='No scheduled snapshots. Set one up on a server page.'
    />
  )
}
