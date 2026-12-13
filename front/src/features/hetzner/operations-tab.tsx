import { useState } from 'react'
import { ChevronLeft, ChevronRight } from 'lucide-react'
import {
  HetznerOperationStatus,
  HetznerResourceKind,
  OPERATIONS_PAGE_SIZE,
  useHetznerOperations,
  type HetznerResourceOperation,
} from '@/api/hetzner'
import { cn } from '@/lib/utils'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { DataTable, type Column } from '@/components/data-table'
import { ProblemAlert } from './list-parts'
import {
  actionLabel,
  formatUTC,
  resourceKindLabel,
  stateSummary,
  statusStyle,
} from './manage'

function State({ label, text }: { label: string; text: string }) {
  if (!text) return null
  return (
    <div className='max-w-sm text-xs'>
      <span className='text-muted-foreground'>{label} </span>
      <span className='font-mono break-words whitespace-normal'>{text}</span>
    </div>
  )
}

const KIND_FILTERS: HetznerResourceKind[] = [
  HetznerResourceKind.SERVER,
  HetznerResourceKind.FIREWALL,
  HetznerResourceKind.SNAPSHOT,
  HetznerResourceKind.VOLUME,
  HetznerResourceKind.SSH_KEY,
]

/** The changes made from Neo Box to this project's resources, newest first. */
export function HetznerOperationsTab({
  connectionId,
}: {
  connectionId: string
}) {
  const [page, setPage] = useState(1)
  const [kind, setKind] = useState<HetznerResourceKind>(
    HetznerResourceKind.UNSPECIFIED
  )
  const ops = useHetznerOperations(connectionId, kind, '', page)
  const total = Number(ops.data?.total ?? 0)
  const pages = Math.max(1, Math.ceil(total / OPERATIONS_PAGE_SIZE))

  const columns: Column<HetznerResourceOperation>[] = [
    {
      header: 'When',
      cell: (o) => (
        <span className='font-mono text-xs whitespace-nowrap'>
          {formatUTC(o.createdAt)}
        </span>
      ),
    },
    {
      header: 'Resource',
      cell: (o) => (
        <div>
          <div className='font-medium'>{o.resourceName || o.resourceId}</div>
          <div className='text-xs text-muted-foreground'>
            {resourceKindLabel[o.resourceKind]}
            {o.resourceName && o.resourceId ? ` #${o.resourceId}` : ''}
          </div>
        </div>
      ),
    },
    {
      header: 'Action',
      cell: (o) => (
        <div className='max-w-xs'>
          <div className='font-medium'>{actionLabel(o.action)}</div>
          {o.requestedSummary && (
            <div className='text-xs break-words whitespace-normal text-muted-foreground'>
              {o.requestedSummary}
            </div>
          )}
        </div>
      ),
    },
    {
      header: 'Change',
      cell: (o) => (
        <div className='space-y-0.5'>
          <State label='Before' text={stateSummary(o.before)} />
          <State label='After' text={stateSummary(o.after)} />
        </div>
      ),
    },
    {
      header: 'Result',
      cell: (o) => {
        const s =
          statusStyle[o.status] ??
          statusStyle[HetznerOperationStatus.UNSPECIFIED]
        return (
          <div className='max-w-xs space-y-1'>
            <Badge className={cn(s.className)} title={s.hint}>
              {s.label}
            </Badge>
            {(o.error || s.hint) && (
              <div className='text-xs break-words whitespace-normal text-muted-foreground'>
                {o.error || s.hint}
              </div>
            )}
          </div>
        )
      },
    },
    {
      header: 'By',
      cell: (o) => <span className='text-xs'>{o.actorName || o.actorId}</span>,
    },
  ]

  return (
    <div className='space-y-4'>
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <p className='text-sm text-muted-foreground'>
          Only changes made from Neo Box are listed; changes in the Hetzner
          Console or other tools are not. SSH key material is never kept.
        </p>
        <Select
          value={String(kind)}
          onValueChange={(v) => {
            setKind(Number(v) as HetznerResourceKind)
            setPage(1)
          }}
        >
          <SelectTrigger className='w-44' aria-label='Resource type'>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value={String(HetznerResourceKind.UNSPECIFIED)}>
              All resources
            </SelectItem>
            {KIND_FILTERS.map((k) => (
              <SelectItem key={k} value={String(k)}>
                {resourceKindLabel[k]}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      {ops.error ? (
        <ProblemAlert error={ops.error} />
      ) : (
        <DataTable
          columns={columns}
          data={ops.data?.operations}
          isLoading={ops.isLoading}
          emptyMessage='No changes made from Neo Box yet'
        />
      )}
      {total > 0 && (
        <div className='flex items-center justify-between gap-2 text-xs text-muted-foreground'>
          <span>
            Page {page} of {pages} · {total.toLocaleString()} in all
          </span>
          {pages > 1 && (
            <div className='flex gap-1'>
              <Button
                size='sm'
                variant='outline'
                disabled={ops.isFetching || page <= 1}
                onClick={() => setPage(page - 1)}
                aria-label='Previous page'
              >
                <ChevronLeft className='h-4 w-4' />
              </Button>
              <Button
                size='sm'
                variant='outline'
                disabled={ops.isFetching || page >= pages}
                onClick={() => setPage(page + 1)}
                aria-label='Next page'
              >
                <ChevronRight className='h-4 w-4' />
              </Button>
            </div>
          )}
        </div>
      )}
    </div>
  )
}
