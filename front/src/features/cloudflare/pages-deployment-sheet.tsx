import { CircleCheck, Copy, ExternalLink, RefreshCw } from 'lucide-react'
import {
  useCloudflarePagesDeployment,
  useCloudflarePagesDeploymentLogs,
  type CloudflarePagesDeployment,
} from '@/api/cloudflare'
import { cn } from '@/lib/utils'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { Skeleton } from '@/components/ui/skeleton'
import { copy } from './clipboard'
import { ProblemAlert } from './list-parts'
import {
  buildLogText,
  deploymentStatus,
  environmentLabel,
  failedStage,
  stageDuration,
  stageLabel,
  stageStatus,
} from './manage'
import { formatTime } from './tunnels'

/**
 * One deployment's build stages and build log, read live from Cloudflare.
 * Nothing here changes anything.
 */
export function DeploymentDetailSheet({
  connectionId,
  name,
  deployment,
  onClose,
}: {
  connectionId: string
  name: string
  /** The row it was opened from; shown until the detail is read. */
  deployment: CloudflarePagesDeployment
  onClose: () => void
}) {
  const detail = useCloudflarePagesDeployment(connectionId, name, deployment.id)
  const logs = useCloudflarePagesDeploymentLogs(
    connectionId,
    name,
    deployment.id
  )
  const d = detail.data?.deployment ?? deployment
  const status = deploymentStatus(d)
  const failed = failedStage(d.stages)
  const refreshing = detail.isFetching || logs.isFetching

  return (
    <Sheet open onOpenChange={(open) => !open && onClose()}>
      <SheetContent className='w-full gap-0 overflow-y-auto sm:max-w-2xl'>
        <SheetHeader>
          <SheetTitle className='flex flex-wrap items-center gap-2'>
            <span className='font-mono text-base'>{d.shortId || d.id}</span>
            <Badge className={status.className}>{status.label}</Badge>
            {d.isLiveProduction && <LiveBadge />}
          </SheetTitle>
          <SheetDescription asChild>
            <div className='space-y-1 text-xs'>
              <div>
                {environmentLabel(d.environment)}
                {d.branch && ` · ${d.branch}`}
                {d.commitHash && ` · ${d.commitHash.slice(0, 7)}`}
                {` · Created ${formatTime(d.createdAt)}`}
              </div>
              {d.commitMessage && <div>{d.commitMessage}</div>}
              {d.url && (
                <a
                  href={d.url}
                  target='_blank'
                  rel='noreferrer noopener'
                  className='inline-flex items-center gap-1 font-mono hover:underline'
                >
                  {d.url} <ExternalLink className='h-3 w-3' />
                </a>
              )}
            </div>
          </SheetDescription>
        </SheetHeader>

        <div className='space-y-6 p-4 pt-0'>
          <div className='flex justify-end'>
            <Button
              size='sm'
              variant='outline'
              disabled={refreshing}
              onClick={() => {
                void detail.refetch()
                void logs.refetch()
              }}
            >
              <RefreshCw
                className={cn('h-3.5 w-3.5', refreshing && 'animate-spin')}
              />{' '}
              Refresh
            </Button>
          </div>

          <section className='space-y-2'>
            <h3 className='text-sm font-semibold'>Stages</h3>
            {detail.error ? (
              <ProblemAlert
                error={detail.error}
                permission='Cloudflare Pages · Read'
              />
            ) : detail.isLoading ? (
              <Skeleton className='h-32 w-full' />
            ) : d.stages.length === 0 ? (
              <p className='text-sm text-muted-foreground'>
                Cloudflare reports no stages for this deployment.
              </p>
            ) : (
              <ol className='divide-y rounded-md border'>
                {d.stages.map((s) => {
                  const st = stageStatus(s)
                  return (
                    <li
                      key={s.name}
                      className='grid grid-cols-[1fr_auto_5rem] items-center gap-3 px-3 py-2 text-sm'
                    >
                      <div className='min-w-0'>
                        <div>{stageLabel(s.name)}</div>
                        <div className='text-xs text-muted-foreground'>
                          {s.startedAt
                            ? `Started ${formatTime(s.startedAt)}`
                            : 'Not started'}
                          {s.endedAt && ` · Ended ${formatTime(s.endedAt)}`}
                        </div>
                      </div>
                      <Badge className={st.className}>{st.label}</Badge>
                      <span className='text-end text-xs text-muted-foreground'>
                        {stageDuration(s)}
                      </span>
                    </li>
                  )
                })}
              </ol>
            )}
          </section>

          <section className='space-y-2'>
            <div className='flex items-center justify-between gap-2'>
              <h3 className='text-sm font-semibold'>Build log</h3>
              {logs.data && logs.data.lines.length > 0 && (
                <Button
                  size='sm'
                  variant='ghost'
                  onClick={() => void copy(buildLogText(logs.data.lines))}
                >
                  <Copy className='h-3.5 w-3.5' /> Copy
                </Button>
              )}
            </div>
            {failed && (
              <Alert variant='destructive'>
                <AlertTitle>
                  The {stageLabel(failed.name)} stage failed
                </AlertTitle>
                <AlertDescription>
                  The reason is usually in the last lines of the log.
                </AlertDescription>
              </Alert>
            )}
            {logs.error ? (
              <ProblemAlert
                error={logs.error}
                permission='Cloudflare Pages · Read'
              />
            ) : logs.isLoading ? (
              <Skeleton className='h-48 w-full' />
            ) : logs.data && logs.data.lines.length > 0 ? (
              <>
                {logs.data.truncated && (
                  <p className='text-xs text-muted-foreground'>
                    Showing the last {logs.data.lines.length} of{' '}
                    {logs.data.total} lines.
                  </p>
                )}
                <pre
                  className='max-h-[28rem] overflow-auto rounded-md border bg-muted/40 p-3 font-mono text-xs leading-relaxed break-all whitespace-pre-wrap'
                  aria-label='Build log'
                >
                  {buildLogText(logs.data.lines)}
                </pre>
              </>
            ) : (
              <p className='rounded-md border border-dashed p-4 text-sm text-muted-foreground'>
                This deployment has no build log (yet). A build that has not
                started, or a deployment that was skipped or uploaded directly,
                has none.
              </p>
            )}
          </section>
        </div>
      </SheetContent>
    </Sheet>
  )
}

/** Marks the production deployment that serves traffic now. */
export function LiveBadge() {
  return (
    <Badge className='bg-success-muted text-success-foreground'>
      <CircleCheck className='h-3 w-3' /> Live
    </Badge>
  )
}
