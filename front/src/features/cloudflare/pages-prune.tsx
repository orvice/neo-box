import { useState } from 'react'
import { ConnectError } from '@connectrpc/connect'
import { TriangleAlert } from 'lucide-react'
import { toast } from 'sonner'
import {
  CloudflarePagesEnvironment as Env,
  type PruneCloudflarePagesDeploymentsResponse as PruneResponse,
  type PruneRequest,
} from '@/api/cloudflare'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { changeError } from './access'
import {
  deploymentStatus,
  environmentLabel,
  parseCount,
  pruneKeepProblem,
  pruneMaxProblem,
  pruneOutcome,
  pruneScanSummary,
  pruneSkipNotes,
  PRUNE_DEFAULT_KEEP,
  PRUNE_DEFAULT_MAX,
  PRUNE_MAX,
} from './manage'
import { FailureAlert, Field, type Failure } from './manage-dialogs'
import { formatTime } from './tunnels'

const BOTH = 'both'

function envOf(v: string): Env {
  return v === BOTH
    ? Env.UNSPECIFIED
    : v === 'production'
      ? Env.PRODUCTION
      : Env.PREVIEW
}

type Step =
  | { kind: 'configure' }
  | { kind: 'review'; request: PruneRequest; plan: PruneResponse }
  | { kind: 'done'; result: PruneResponse }

/**
 * Deletes old deployments in two steps: choose the filters and preview what
 * would be deleted (nothing is deleted or logged), then confirm. The live
 * production deployment is always protected, and the list is checked again
 * by the server when the deletion runs.
 */
export function PruneDeploymentsDialog({
  preview,
  run,
  onClose,
}: {
  preview: (req: PruneRequest) => Promise<PruneResponse>
  run: (req: PruneRequest) => Promise<PruneResponse>
  onClose: () => void
}) {
  const [step, setStep] = useState<Step>({ kind: 'configure' })
  const [environment, setEnvironment] = useState('preview')
  const [onlyFailed, setOnlyFailed] = useState(false)
  const [keep, setKeep] = useState(String(PRUNE_DEFAULT_KEEP))
  const [max, setMax] = useState(String(PRUNE_DEFAULT_MAX))
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [failure, setFailure] = useState<Failure>()
  const [pending, setPending] = useState(false)

  function request(): PruneRequest | undefined {
    const found: Record<string, string> = {}
    const keepProblem = pruneKeepProblem(keep)
    if (keepProblem) found.keep = keepProblem
    const maxProblem = pruneMaxProblem(max)
    if (maxProblem) found.max = maxProblem
    setErrors(found)
    if (Object.keys(found).length > 0) return undefined
    return {
      environment: envOf(environment),
      onlyFailedOrCanceled: onlyFailed,
      keepLatest: parseCount(keep) ?? 0,
      maxDelete: parseCount(max) ?? PRUNE_DEFAULT_MAX,
    }
  }

  async function handlePreview() {
    const req = request()
    if (!req || pending) return
    setFailure(undefined)
    setPending(true)
    try {
      const plan = await preview(req)
      setStep({ kind: 'review', request: req, plan })
    } catch (err) {
      setFailure({
        uncertain: false,
        message: ConnectError.from(err).rawMessage,
      })
    } finally {
      setPending(false)
    }
  }

  async function handleDelete(req: PruneRequest) {
    if (pending) return
    setFailure(undefined)
    setPending(true)
    try {
      const result = await run(req)
      const o = pruneOutcome(result)
      if (o.kind === 'success') toast.success(o.message)
      else if (o.kind === 'warning')
        toast.warning(o.message, { duration: 10000 })
      else toast.info(o.message)
      if (result.result?.operationLogError)
        toast.warning(result.result.operationLogError)
      setStep({ kind: 'done', result })
    } catch (err) {
      setFailure(changeError(err, 'deployments'))
    } finally {
      setPending(false)
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && !pending && onClose()}>
      <DialogContent className='sm:max-w-2xl'>
        <DialogHeader>
          <DialogTitle>Prune deployments</DialogTitle>
          <DialogDescription>
            {step.kind === 'configure' &&
              'Delete old deployments in bulk. You see exactly what would be deleted before anything is.'}
            {step.kind === 'review' &&
              'Review the deployments that will be deleted. This cannot be undone.'}
            {step.kind === 'done' && 'The prune has finished.'}
          </DialogDescription>
        </DialogHeader>

        {step.kind === 'configure' && (
          <div className='space-y-4'>
            <Field label='Environment' id='prune-env'>
              <Select value={environment} onValueChange={setEnvironment}>
                <SelectTrigger id='prune-env' className='w-full'>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value='preview'>Preview</SelectItem>
                  <SelectItem value='production'>Production</SelectItem>
                  <SelectItem value={BOTH}>Both</SelectItem>
                </SelectContent>
              </Select>
            </Field>
            <div className='flex items-start gap-2 rounded-md border p-3'>
              <Checkbox
                id='prune-failed'
                checked={onlyFailed}
                onCheckedChange={(v) => setOnlyFailed(v === true)}
              />
              <div>
                <Label htmlFor='prune-failed'>
                  Only failed, canceled or skipped deployments
                </Label>
                <p className='text-xs text-muted-foreground'>
                  Successful deployments are left alone.
                </p>
              </div>
            </div>
            <div className='grid gap-4 sm:grid-cols-2'>
              <Field
                label='Keep the newest'
                id='prune-keep'
                error={errors.keep}
                hint='Per environment, whatever their state.'
              >
                <Input
                  id='prune-keep'
                  inputMode='numeric'
                  value={keep}
                  onChange={(e) => setKeep(e.target.value)}
                  autoComplete='off'
                />
              </Field>
              <Field
                label='Delete at most'
                id='prune-max'
                error={errors.max}
                hint={`Up to ${PRUNE_MAX} at a time, the oldest first.`}
              >
                <Input
                  id='prune-max'
                  inputMode='numeric'
                  value={max}
                  onChange={(e) => setMax(e.target.value)}
                  autoComplete='off'
                />
              </Field>
            </div>
            <p className='text-xs text-muted-foreground'>
              The live production deployment is always protected, and so is any
              build that is still running.
            </p>
            {failure && <FailureAlert failure={failure} title='Not checked' />}
          </div>
        )}

        {step.kind === 'review' && <Review plan={step.plan} />}
        {step.kind === 'review' && failure && (
          <FailureAlert failure={failure} title='Not done' />
        )}

        {step.kind === 'done' && <Done result={step.result} />}

        <DialogFooter>
          {step.kind === 'configure' && (
            <>
              <Button variant='outline' onClick={onClose} disabled={pending}>
                Cancel
              </Button>
              <Button onClick={handlePreview} disabled={pending}>
                {pending ? 'Checking…' : 'Preview'}
              </Button>
            </>
          )}
          {step.kind === 'review' && (
            <>
              <Button
                variant='outline'
                disabled={pending}
                onClick={() => {
                  setFailure(undefined)
                  setStep({ kind: 'configure' })
                }}
              >
                Back
              </Button>
              <Button
                variant='destructive'
                disabled={pending || step.plan.candidates.length === 0}
                onClick={() => handleDelete(step.request)}
              >
                {pending
                  ? 'Deleting…'
                  : step.plan.candidates.length === 0
                    ? 'Nothing to delete'
                    : `Delete ${step.plan.candidates.length} deployment${step.plan.candidates.length === 1 ? '' : 's'}`}
              </Button>
            </>
          )}
          {step.kind === 'done' && <Button onClick={onClose}>Close</Button>}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function SkipNotes({ plan }: { plan: PruneResponse }) {
  const notes = pruneSkipNotes(plan)
  return (
    <div className='space-y-1 text-xs text-muted-foreground'>
      <p>{pruneScanSummary(plan)}</p>
      <p>The live production deployment is always protected.</p>
      {notes.length > 0 && (
        <ul className='list-disc ps-4'>
          {notes.map((n) => (
            <li key={n}>{n}</li>
          ))}
        </ul>
      )}
    </div>
  )
}

function Review({ plan }: { plan: PruneResponse }) {
  return (
    <div className='space-y-3'>
      {plan.truncated && (
        <Alert>
          <TriangleAlert />
          <AlertTitle>Only the newest deployments were checked</AlertTitle>
          <AlertDescription>
            There are older deployments that were not looked at. Prune again
            after this one to reach them.
          </AlertDescription>
        </Alert>
      )}
      {plan.candidates.length === 0 ? (
        <p className='rounded-md border p-4 text-sm'>
          Nothing matches: no deployment would be deleted.
        </p>
      ) : (
        <div className='max-h-64 overflow-y-auto rounded-md border'>
          <ul className='divide-y text-xs'>
            {plan.candidates.map((d) => {
              const s = deploymentStatus(d)
              return (
                <li
                  key={d.id}
                  className='flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2'
                >
                  <span className='font-mono'>{d.shortId || d.id}</span>
                  <Badge variant='secondary'>
                    {environmentLabel(d.environment)}
                  </Badge>
                  <span className='min-w-0 flex-1 truncate'>
                    {d.branch || '-'}
                  </span>
                  <Badge className={s.className}>{s.label}</Badge>
                  <span className='text-muted-foreground'>
                    {formatTime(d.createdAt)}
                  </span>
                </li>
              )
            })}
          </ul>
        </div>
      )}
      <SkipNotes plan={plan} />
      <p className='text-xs text-muted-foreground'>
        The list is checked again when you confirm.
      </p>
    </div>
  )
}

function Done({ result }: { result: PruneResponse }) {
  const o = pruneOutcome(result)
  return (
    <div className='space-y-3'>
      <Alert variant={o.kind === 'warning' ? 'destructive' : 'default'}>
        {o.kind === 'warning' && <TriangleAlert />}
        <AlertTitle>{o.message}</AlertTitle>
        <AlertDescription>{pruneScanSummary(result)}</AlertDescription>
      </Alert>
      {result.failures.length > 0 && (
        <div className='space-y-1'>
          <p className='text-sm font-medium'>Not deleted</p>
          <ul className='max-h-40 space-y-1 overflow-y-auto rounded-md border p-3 text-xs'>
            {result.failures.map((f) => (
              <li key={f.id}>
                <span className='font-mono'>{f.shortId || f.id}</span>
                <span className='text-muted-foreground'>: {f.error}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  )
}
