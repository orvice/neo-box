import { useMemo, useState } from 'react'
import {
  useCloudflarePagesEnvSyncPlan,
  type CloudflarePagesEnvironment as Env,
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
import { Label } from '@/components/ui/label'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import { changeError, moduleProblem } from './access'
import {
  environmentLabel,
  MAX_IMPORT_VARIABLES,
  parseDotenv,
  syncSummary,
} from './manage'
import {
  ConfirmChangeDialog,
  FailureAlert,
  type Failure,
} from './manage-dialogs'

/**
 * Imports variables from pasted .env text into one environment in a single
 * write. Each variable is plain text or a secret. Values stay in this dialog
 * and the request; nothing here ever echoes one back.
 */
export function EnvImportDialog({
  env,
  existing,
  run,
  onClose,
}: {
  env: Env
  /** Names the environment already has, to show what an import replaces. */
  existing: Set<string>
  run: (
    variables: { name: string; value: string; secret: boolean }[]
  ) => Promise<void>
  onClose: () => void
}) {
  const [text, setText] = useState('')
  const [secrets, setSecrets] = useState<Set<string>>(new Set())
  const [failure, setFailure] = useState<Failure>()
  const [pending, setPending] = useState(false)
  const parsed = useMemo(() => parseDotenv(text), [text])
  const { entries, problems } = parsed
  const overLimit = entries.length > MAX_IMPORT_VARIABLES
  const replaced = entries.filter((e) => existing.has(e.name)).length
  const allSecret =
    entries.length > 0 && entries.every((e) => secrets.has(e.name))

  function toggle(name: string, on: boolean) {
    setSecrets((s) => {
      const next = new Set(s)
      if (on) next.add(name)
      else next.delete(name)
      return next
    })
  }

  async function submit() {
    if (pending || entries.length === 0 || overLimit) return
    setFailure(undefined)
    setPending(true)
    try {
      await run(
        entries.map((e) => ({
          name: e.name,
          value: e.value,
          secret: secrets.has(e.name),
        }))
      )
      onClose()
    } catch (err) {
      setFailure(changeError(err, 'variables'))
      setPending(false)
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && !pending && onClose()}>
      <DialogContent className='max-h-[90vh] overflow-y-auto sm:max-w-2xl'>
        <DialogHeader>
          <DialogTitle>
            Import variables into {environmentLabel(env).toLowerCase()}
          </DialogTitle>
          <DialogDescription>
            Paste the contents of a .env file. A variable with an existing name
            is replaced. Applies to new deployments only. Values are sent to
            Cloudflare and are never stored or logged by Neo Box.
          </DialogDescription>
        </DialogHeader>
        <div className='space-y-4'>
          <div className='space-y-2'>
            <Label htmlFor='env-import-text'>.env contents</Label>
            <Textarea
              id='env-import-text'
              value={text}
              onChange={(e) => setText(e.target.value)}
              rows={8}
              placeholder={'API_URL=https://api.example.com\nTOKEN=abc123'}
              className='font-mono text-xs'
              autoComplete='off'
              spellCheck={false}
              disabled={pending}
            />
          </div>
          {problems.length > 0 && (
            <Alert variant='destructive'>
              <AlertTitle>
                {problems.length} line{problems.length === 1 ? '' : 's'} cannot
                be imported
              </AlertTitle>
              <AlertDescription>
                <ul className='list-disc ps-4 text-xs'>
                  {problems.map((p) => (
                    <li key={p.line}>
                      Line {p.line}: {p.message}
                    </li>
                  ))}
                </ul>
              </AlertDescription>
            </Alert>
          )}
          {overLimit && (
            <p className='text-xs text-danger-foreground'>
              At most {MAX_IMPORT_VARIABLES} variables at a time.
            </p>
          )}
          {entries.length > 0 && (
            <div className='space-y-2'>
              <div className='flex flex-wrap items-center justify-between gap-2'>
                <div className='text-sm'>
                  {entries.length} variable{entries.length === 1 ? '' : 's'}
                  {replaced > 0 && (
                    <span className='text-muted-foreground'>
                      {' '}
                      · {replaced} replace existing
                    </span>
                  )}
                </div>
                <div className='flex items-center gap-2'>
                  <Checkbox
                    id='env-import-all-secret'
                    checked={allSecret}
                    onCheckedChange={(v) =>
                      setSecrets(
                        v === true
                          ? new Set(entries.map((e) => e.name))
                          : new Set()
                      )
                    }
                  />
                  <Label htmlFor='env-import-all-secret' className='text-xs'>
                    Encrypt all as secrets
                  </Label>
                </div>
              </div>
              <ul className='divide-y rounded-md border text-xs'>
                {entries.map((e) => (
                  <li
                    key={e.name}
                    className='flex items-center justify-between gap-3 px-3 py-1.5'
                  >
                    <span className='min-w-0 font-mono break-all'>
                      {e.name}
                      {existing.has(e.name) && (
                        <Badge variant='secondary' className='ms-2'>
                          replaces
                        </Badge>
                      )}
                    </span>
                    <span className='flex shrink-0 items-center gap-2'>
                      <Checkbox
                        id={`env-import-${e.name}`}
                        checked={secrets.has(e.name)}
                        onCheckedChange={(v) => toggle(e.name, v === true)}
                      />
                      <Label
                        htmlFor={`env-import-${e.name}`}
                        className='text-xs'
                      >
                        Secret
                      </Label>
                    </span>
                  </li>
                ))}
              </ul>
              <p className='text-xs text-muted-foreground'>
                A secret can be replaced but its value is never shown again.
              </p>
            </div>
          )}
          {failure && <FailureAlert failure={failure} title='Not imported' />}
        </div>
        <DialogFooter>
          <Button variant='outline' onClick={onClose} disabled={pending}>
            Cancel
          </Button>
          <Button
            onClick={() => void submit()}
            disabled={pending || entries.length === 0 || overLimit}
          >
            {pending
              ? 'Importing…'
              : entries.length === 0
                ? 'Import'
                : `Import ${entries.length} variable${entries.length === 1 ? '' : 's'}`}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function NameList({ title, names }: { title: string; names: string[] }) {
  if (names.length === 0) return null
  return (
    <div className='space-y-1'>
      <div className='text-xs font-medium'>
        {title} ({names.length})
      </div>
      <div className='flex flex-wrap gap-1'>
        {names.map((n) => (
          <Badge key={n} variant='secondary' className='font-mono'>
            {n}
          </Badge>
        ))}
      </div>
    </div>
  )
}

/**
 * Copies one environment's plain text variables to the other. The backend
 * works out what would be added and overwritten (and which secrets are
 * skipped) before anything is confirmed; only names are shown.
 */
export function EnvSyncDialog({
  connectionId,
  name,
  from,
  to,
  run,
  onClose,
}: {
  connectionId: string
  name: string
  from: Env
  to: Env
  run: () => Promise<void>
  onClose: () => void
}) {
  const plan = useCloudflarePagesEnvSyncPlan(connectionId, name, from, to)
  const fromLabel = environmentLabel(from).toLowerCase()
  const toLabel = environmentLabel(to).toLowerCase()
  const p = plan.data
  const nothing = !!p && p.addedNames.length + p.overwrittenNames.length === 0

  const body = plan.isLoading ? (
    <Skeleton className='h-24 w-full' />
  ) : plan.error ? (
    <Alert variant='destructive'>
      <AlertTitle>{moduleProblem(plan.error).title}</AlertTitle>
      <AlertDescription>{moduleProblem(plan.error).message}</AlertDescription>
    </Alert>
  ) : p ? (
    <div className='space-y-3 text-sm'>
      <p className='text-xs text-muted-foreground'>
        Only plain text variables are copied; secrets are skipped, and a secret
        in {toLabel} is never replaced.
      </p>
      {nothing ? (
        <p>
          Nothing to copy: {toLabel} already has every plain text variable of{' '}
          {fromLabel}.
        </p>
      ) : (
        <>
          <div className='text-xs text-muted-foreground'>{syncSummary(p)}</div>
          <NameList title='Will be added' names={p.addedNames} />
          <NameList title='Will be overwritten' names={p.overwrittenNames} />
        </>
      )}
      <NameList title='Secrets skipped' names={p.skippedSecretNames} />
      <NameList
        title={`Secrets kept in ${toLabel}`}
        names={p.keptSecretNames}
      />
    </div>
  ) : null

  return (
    <ConfirmChangeDialog
      title={`Copy ${fromLabel} variables to ${toLabel}?`}
      description='Applies to new deployments only.'
      confirmLabel={nothing ? 'Nothing to copy' : 'Copy variables'}
      pendingLabel='Copying…'
      destructive={false}
      disabled={!p || nothing}
      what='variables'
      run={run}
      onClose={onClose}
    >
      {body}
    </ConfirmChangeDialog>
  )
}
