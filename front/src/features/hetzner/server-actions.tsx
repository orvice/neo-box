import { useState } from 'react'
import {
  Camera,
  Pencil,
  Power,
  PowerOff,
  RefreshCw,
  RotateCcw,
  ShieldCheck,
  Archive,
} from 'lucide-react'
import { toast } from 'sonner'
import {
  HetznerServerPowerAction,
  useHetznerChanges,
  type HetznerServerSummary,
} from '@/api/hetzner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { changeError } from '@/features/cloudflare/access'
import { announceResult, READ_ONLY_TOKEN_HINT } from './announce'
import { HetznerConfirmDialog, HetznerFormDialog } from './change-dialogs'
import {
  checkLabelsText,
  checkServerName,
  formatLabels,
  parseLabels,
  powerActionIsForced,
  powerActionLabel,
  powerActionNeedsConfirm,
  powerActionWarning,
  powerActionsFor,
} from './manage'

const powerIcon: Record<HetznerServerPowerAction, typeof Power> = {
  [HetznerServerPowerAction.UNSPECIFIED]: Power,
  [HetznerServerPowerAction.POWER_ON]: Power,
  [HetznerServerPowerAction.SHUTDOWN]: PowerOff,
  [HetznerServerPowerAction.REBOOT]: RefreshCw,
  [HetznerServerPowerAction.POWER_OFF]: PowerOff,
  [HetznerServerPowerAction.RESET]: RotateCcw,
}

type Dialog =
  | { kind: 'power'; action: HetznerServerPowerAction }
  | { kind: 'backups' }
  | { kind: 'protection' }
  | { kind: 'edit' }
  | { kind: 'snapshot' }

/** Day-2 operations of one server: power, backups, protection, name, snapshot. */
export function ServerActionsCard({
  connectionId,
  server,
}: {
  connectionId: string
  server: HetznerServerSummary
}) {
  const changes = useHetznerChanges(connectionId)
  const [dialog, setDialog] = useState<Dialog>()
  const close = () => setDialog(undefined)
  const actions = powerActionsFor(server.status)
  const protectedFromDelete = Boolean(server.protection?.delete)

  function runPower(action: HetznerServerPowerAction) {
    return changes.power
      .mutateAsync({ serverId: server.id, action })
      .then((r) =>
        announceResult(r, `${powerActionLabel[action]} sent to ${server.name}.`)
      )
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Manage</CardTitle>
        <CardDescription>{READ_ONLY_TOKEN_HINT}</CardDescription>
      </CardHeader>
      <CardContent className='space-y-5 text-sm'>
        <div className='space-y-2'>
          <div className='font-medium'>Power</div>
          <div className='flex flex-wrap gap-2'>
            {actions.length === 0 && (
              <p className='text-muted-foreground'>
                The server is {server.status || 'in an unknown state'}; power
                actions are available once it is running or off.
              </p>
            )}
            {actions.map((action) => {
              const Icon = powerIcon[action]
              return (
                <Button
                  key={action}
                  variant={
                    powerActionIsForced(action) ? 'destructive' : 'outline'
                  }
                  onClick={() =>
                    powerActionNeedsConfirm(action)
                      ? setDialog({ kind: 'power', action })
                      : void runPower(action).catch((err) =>
                          toast.error(
                            changeError(err, 'server status', 'Hetzner').message
                          )
                        )
                  }
                >
                  <Icon className='h-4 w-4' />
                  {powerActionLabel[action]}
                </Button>
              )
            })}
          </div>
        </div>

        <div className='flex flex-wrap gap-2'>
          <Button variant='outline' onClick={() => setDialog({ kind: 'edit' })}>
            <Pencil className='h-4 w-4' /> Rename / labels
          </Button>
          <Button
            variant='outline'
            onClick={() => setDialog({ kind: 'snapshot' })}
          >
            <Camera className='h-4 w-4' /> Create snapshot
          </Button>
          <Button
            variant='outline'
            onClick={() => setDialog({ kind: 'backups' })}
          >
            <Archive className='h-4 w-4' />
            {server.backupEnabled ? 'Disable backups' : 'Enable backups'}
          </Button>
          <Button
            variant='outline'
            onClick={() => setDialog({ kind: 'protection' })}
          >
            <ShieldCheck className='h-4 w-4' /> Protection
          </Button>
        </div>

        <div className='flex flex-wrap items-center gap-2 text-xs text-muted-foreground'>
          <Badge variant='outline' className='font-normal'>
            Backups {server.backupEnabled ? 'on' : 'off'}
          </Badge>
          <Badge variant='outline' className='font-normal'>
            Delete &amp; rebuild protection {protectedFromDelete ? 'on' : 'off'}
          </Badge>
        </div>
      </CardContent>

      {dialog?.kind === 'power' && (
        <HetznerConfirmDialog
          title={`${powerActionLabel[dialog.action]} ${server.name}?`}
          description={
            powerActionWarning[dialog.action] ??
            'This changes the power state of the server.'
          }
          confirmLabel={powerActionLabel[dialog.action]}
          pendingLabel='Sending…'
          what='server status'
          destructive={powerActionIsForced(dialog.action)}
          run={() => runPower(dialog.action)}
          onClose={close}
        />
      )}
      {dialog?.kind === 'backups' && (
        <HetznerConfirmDialog
          title={`${server.backupEnabled ? 'Disable' : 'Enable'} backups for ${server.name}?`}
          description={
            server.backupEnabled
              ? 'Hetzner deletes the existing automatic backups of this server when backups are disabled.'
              : 'Hetzner keeps up to seven daily backups of the server and charges 20% of the server price on top.'
          }
          confirmLabel={
            server.backupEnabled ? 'Disable backups' : 'Enable backups'
          }
          what='server backups'
          destructive={server.backupEnabled}
          run={() =>
            changes.setBackups
              .mutateAsync({
                serverId: server.id,
                enabled: !server.backupEnabled,
              })
              .then((r) =>
                announceResult(
                  r,
                  server.backupEnabled
                    ? 'Backups disabled.'
                    : 'Backups enabled.'
                )
              )
          }
          onClose={close}
        />
      )}
      {dialog?.kind === 'protection' && (
        <HetznerFormDialog
          title={`Protection for ${server.name}`}
          description='Hetzner refuses to delete or rebuild a protected server until protection is removed.'
          submitLabel='Save'
          what='server protection'
          fields={[]}
          toggles={[
            {
              name: 'protect',
              label: 'Protect from deletion and rebuild',
              hint: 'Delete and rebuild protection can only be set together.',
              initial: protectedFromDelete,
            },
          ]}
          run={async ({ on }) => {
            const r = await changes.setProtection.mutateAsync({
              serverId: server.id,
              delete: on.protect,
              rebuild: on.protect,
            })
            announceResult(r, 'Protection updated.')
          }}
          onClose={close}
        />
      )}
      {dialog?.kind === 'edit' && (
        <HetznerFormDialog
          title={`Rename ${server.name}`}
          description='Labels replace the whole label set: leave a label out to remove it.'
          submitLabel='Save'
          what='server name and labels'
          fields={[
            {
              name: 'name',
              label: 'Name',
              initial: server.name,
              hint: 'A hostname: letters, digits, "-" and ".".',
              check: checkServerName,
            },
            {
              name: 'labels',
              label: 'Labels',
              initial: formatLabels(server.labels)
                .split('\n')
                .filter(Boolean)
                .join(', '),
              placeholder: 'env=prod, team=core',
              hint: 'Comma separated key=value pairs.',
              mono: true,
              check: checkLabelsText,
            },
          ]}
          run={async ({ text }) => {
            const parsed = parseLabels(text.labels)
            if (!parsed.ok) throw new Error(parsed.error)
            const r = await changes.updateServer.mutateAsync({
              serverId: server.id,
              name: text.name,
              labels: parsed.labels,
            })
            announceResult(r, 'Server updated.')
          }}
          onClose={close}
        />
      )}
      {dialog?.kind === 'snapshot' && (
        <HetznerFormDialog
          title={`Snapshot ${server.name}`}
          description='A snapshot is billed per GB per month until you delete it. It can take a few minutes; the server keeps running.'
          submitLabel='Create snapshot'
          pendingLabel='Creating…'
          what='snapshots'
          fields={[
            {
              name: 'description',
              label: 'Description',
              placeholder: `${server.name} before upgrade`,
              hint: 'Optional.',
              check: (v) =>
                v.length > 255 ? 'Use at most 255 characters.' : undefined,
            },
          ]}
          run={async ({ text }) => {
            const r = await changes.createSnapshot.mutateAsync({
              serverId: server.id,
              description: text.description,
              labels: {},
            })
            announceResult(r, 'Snapshot created.')
          }}
          onClose={close}
        />
      )}
    </Card>
  )
}
