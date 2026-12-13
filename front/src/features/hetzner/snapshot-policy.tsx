import { useState } from 'react'
import { CalendarClock } from 'lucide-react'
import { toast } from 'sonner'
import {
  useHetznerChanges,
  useHetznerSnapshotPolicy,
  type HetznerServerSummary,
  type HetznerSnapshotPolicy,
} from '@/api/hetzner'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import { HetznerConfirmDialog, HetznerFormDialog } from './change-dialogs'
import { formatRelativeTime } from './format'
import { ProblemAlert } from './list-parts'
import {
  checkCronExpr,
  checkRetention,
  CRON_PRESETS,
  MAX_RETENTION,
  policyRunSummary,
  policyScheduleSummary,
} from './manage'

/** The scheduled-snapshot policy of one server. */
export function SnapshotPolicyCard({
  connectionId,
  server,
}: {
  connectionId: string
  server: HetznerServerSummary
}) {
  const policy = useHetznerSnapshotPolicy(connectionId, server.id)
  const [dialog, setDialog] = useState<'edit' | 'delete'>()
  const p = policy.data

  return (
    <Card>
      <CardHeader>
        <CardTitle className='flex items-center gap-2'>
          <CalendarClock className='h-4 w-4' /> Scheduled snapshots
        </CardTitle>
        <CardDescription>
          Neo Box snapshots this server on a schedule and keeps the newest few.
          Only snapshots it took itself are ever deleted; manual snapshots are
          never touched. Each snapshot is billed storage.
        </CardDescription>
      </CardHeader>
      <CardContent className='space-y-3 text-sm'>
        {policy.isLoading ? (
          <Skeleton className='h-12' />
        ) : policy.error ? (
          <ProblemAlert error={policy.error} />
        ) : p ? (
          <PolicySummary policy={p} />
        ) : (
          <p className='text-muted-foreground'>No schedule set.</p>
        )}
        <div className='flex flex-wrap gap-2'>
          <Button variant='outline' onClick={() => setDialog('edit')}>
            {p ? 'Edit schedule' : 'Set up schedule'}
          </Button>
          {p && (
            <Button variant='outline' onClick={() => setDialog('delete')}>
              Remove schedule
            </Button>
          )}
        </div>
      </CardContent>
      {dialog === 'edit' && (
        <PolicyDialog
          connectionId={connectionId}
          server={server}
          policy={p ?? undefined}
          onClose={() => setDialog(undefined)}
        />
      )}
      {dialog === 'delete' && p && (
        <RemovePolicyDialog
          connectionId={connectionId}
          server={server}
          onClose={() => setDialog(undefined)}
        />
      )}
    </Card>
  )
}

export function PolicySummary({ policy }: { policy: HetznerSnapshotPolicy }) {
  const run = policyRunSummary(policy.lastStatus, policy.lastError)
  return (
    <div className='space-y-1'>
      <div className='flex flex-wrap items-center gap-2'>
        <Badge variant={policy.enabled ? 'secondary' : 'outline'}>
          {policy.enabled ? 'Enabled' : 'Paused'}
        </Badge>
        <span className='font-mono text-xs'>
          {policyScheduleSummary(policy)}
        </span>
      </div>
      <p
        className={cn(
          'text-xs break-words',
          run.tone === 'danger' && 'text-danger-foreground',
          run.tone === 'success' && 'text-success-foreground',
          run.tone === 'muted' && 'text-muted-foreground'
        )}
      >
        {run.label}
        {policy.lastRunAt ? ` · ${formatRelativeTime(policy.lastRunAt)}` : ''}
      </p>
    </div>
  )
}

function PolicyDialog({
  connectionId,
  server,
  policy,
  onClose,
}: {
  connectionId: string
  server: HetznerServerSummary
  policy?: HetznerSnapshotPolicy
  onClose: () => void
}) {
  const changes = useHetznerChanges(connectionId)
  return (
    <HetznerFormDialog
      title={`Scheduled snapshots of ${server.name}`}
      description={
        <>
          Cron schedule, at most once an hour. Add{' '}
          <code>CRON_TZ=Europe/Berlin </code>
          in front to use another time zone (default UTC). Presets:{' '}
          {CRON_PRESETS.map((c) => `${c.label} (${c.expr})`).join('; ')}.
        </>
      }
      submitLabel='Save schedule'
      what='snapshots'
      fields={[
        {
          name: 'cron',
          label: 'Schedule',
          initial: policy?.cronExpr ?? CRON_PRESETS[0].expr,
          mono: true,
          check: checkCronExpr,
        },
        {
          name: 'retention',
          label: 'Snapshots to keep',
          initial: String(policy?.retentionCount ?? 7),
          hint: `1 to ${MAX_RETENTION}. Older scheduled snapshots are deleted after each run.`,
          check: checkRetention,
        },
        {
          name: 'prefix',
          label: 'Description prefix',
          initial: policy?.descriptionPrefix ?? 'neobox',
          hint: 'Snapshots are described as "<prefix> <date>".',
          check: (v) =>
            v.length > 100 ? 'Use at most 100 characters.' : undefined,
        },
      ]}
      toggles={[
        {
          name: 'enabled',
          label: 'Enabled',
          hint: 'Untick to pause the schedule and keep its settings.',
          initial: policy?.enabled ?? true,
        },
      ]}
      run={async ({ text, on }) => {
        await changes.upsertPolicy.mutateAsync({
          serverId: server.id,
          enabled: on.enabled,
          cronExpr: text.cron,
          retentionCount: Number(text.retention),
          descriptionPrefix: text.prefix,
        })
        toast.success('Snapshot schedule saved.')
      }}
      onClose={onClose}
    />
  )
}

function RemovePolicyDialog({
  connectionId,
  server,
  onClose,
}: {
  connectionId: string
  server: HetznerServerSummary
  onClose: () => void
}) {
  const changes = useHetznerChanges(connectionId)
  return (
    <HetznerConfirmDialog
      title={`Remove the schedule for ${server.name}?`}
      description='No more snapshots are taken. Snapshots that already exist are kept.'
      confirmLabel='Remove schedule'
      what='snapshots'
      run={async () => {
        await changes.deletePolicy.mutateAsync({ serverId: server.id })
        toast.success('Snapshot schedule removed.')
      }}
      onClose={onClose}
    />
  )
}
