import { Pencil } from 'lucide-react'
import { toast } from 'sonner'
import {
  CloudflarePagesEnvironment as Env,
  type CloudflarePagesRuntime,
} from '@/api/cloudflare'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import {
  compatibilityDateProblem,
  compatibilityFlagsProblem,
  environmentLabel,
  groupBindings,
  parseFlags,
  placementLabel,
  runtimeSwitchPatch,
  sameFlags,
  usageModelLabel,
} from './manage'
import { FormDialog } from './manage-dialogs'
import { Section } from './section'

/** What a runtime edit sends: only what changed. */
export type RuntimePatch = {
  compatibilityDate?: string
  compatibilityFlags?: string[]
  failOpen?: boolean
  alwaysUseLatestCompatibilityDate?: boolean
  /** "smart" turns Smart Placement on; "off" turns it off. */
  placementMode?: string
}

/**
 * One environment's Functions runtime settings and bindings, as the Worker
 * page shows them. Bindings are read-only: only their names and kinds are
 * known here, never their settings.
 */
export function RuntimeSection({
  env,
  runtime,
  loading,
  onEdit,
}: {
  env: Env
  runtime: CloudflarePagesRuntime | undefined
  loading: boolean
  onEdit: () => void
}) {
  if (loading || !runtime)
    return (
      <Section title={`${environmentLabel(env)} runtime`}>
        <Skeleton className='h-28 w-full' />
      </Section>
    )
  const groups = groupBindings(runtime.bindings)
  return (
    <Section
      title={`${environmentLabel(env)} runtime`}
      description={
        env === Env.PRODUCTION
          ? 'Pages Functions settings of production deployments.'
          : 'Pages Functions settings of preview deployments.'
      }
      action={
        <Button size='sm' variant='outline' onClick={onEdit}>
          <Pencil className='h-3.5 w-3.5' /> Edit runtime
        </Button>
      }
    >
      <div className='rounded-md border p-4'>
        <dl className='grid grid-cols-[11rem_1fr] gap-x-3 gap-y-2 text-sm'>
          <dt className='text-muted-foreground'>Compatibility date</dt>
          <dd className='font-mono text-xs'>
            {runtime.compatibilityDate || '-'}
            {runtime.alwaysUseLatestCompatibilityDate && (
              <span className='ms-2 font-sans text-muted-foreground'>
                (always uses the latest)
              </span>
            )}
          </dd>
          <dt className='text-muted-foreground'>Always use latest date</dt>
          <dd className='text-xs'>
            {runtime.alwaysUseLatestCompatibilityDate === undefined
              ? 'Cloudflare default'
              : runtime.alwaysUseLatestCompatibilityDate
                ? 'On: new deployments use the newest compatibility date'
                : 'Off: the date above is used'}
          </dd>
          <dt className='text-muted-foreground'>Compatibility flags</dt>
          <dd className='flex flex-wrap gap-1'>
            {runtime.compatibilityFlags.length === 0 && (
              <span className='text-xs text-muted-foreground'>None</span>
            )}
            {runtime.compatibilityFlags.map((f) => (
              <Badge key={f} variant='secondary' className='font-mono'>
                {f}
              </Badge>
            ))}
          </dd>
          <dt className='text-muted-foreground'>Fail open</dt>
          <dd className='text-xs'>
            {runtime.failOpen === undefined
              ? 'Cloudflare default'
              : runtime.failOpen
                ? 'On: requests pass through when Functions fail'
                : 'Off: requests fail when Functions fail'}
          </dd>
          <dt className='text-muted-foreground'>Placement</dt>
          <dd className='text-xs'>
            {placementLabel(runtime.placementMode)}
            {runtime.placementMode === 'smart' && (
              <span className='ms-2 text-muted-foreground'>
                Cloudflare runs Functions close to your back end
              </span>
            )}
          </dd>
          <dt className='text-muted-foreground'>Usage model</dt>
          <dd className='text-xs'>{usageModelLabel(runtime.usageModel)}</dd>
          <dt className='text-muted-foreground'>Bindings</dt>
          <dd className='space-y-2'>
            {groups.length === 0 && (
              <span className='text-xs text-muted-foreground'>None</span>
            )}
            {groups.map((g) => (
              <div key={g.type} className='flex flex-wrap items-center gap-1'>
                <span className='me-1 w-32 text-xs text-muted-foreground'>
                  {g.label}
                </span>
                {g.names.map((n) => (
                  <Badge key={n} variant='secondary' className='font-mono'>
                    {n}
                  </Badge>
                ))}
              </div>
            ))}
            {groups.length > 0 && (
              <p className='text-xs text-muted-foreground'>
                Bindings are shown by name only; change them in your project or
                the Cloudflare dashboard.
              </p>
            )}
          </dd>
        </dl>
      </div>
    </Section>
  )
}

/**
 * Edits an environment's compatibility date, flags, fail-open, "always use
 * latest date" and Smart Placement settings.
 */
export function RuntimeDialog({
  env,
  runtime,
  run,
  onClose,
}: {
  env: Env
  runtime: CloudflarePagesRuntime
  run: (patch: RuntimePatch) => Promise<void>
  onClose: () => void
}) {
  // Cloudflare's own default for fail open is on.
  const currentFailOpen = runtime.failOpen ?? true
  return (
    <FormDialog
      title={`Edit ${environmentLabel(env).toLowerCase()} runtime`}
      description='Applies to new deployments only. Variables and bindings are not touched.'
      submitLabel='Save runtime'
      what='runtime settings'
      fields={[
        {
          name: 'compatibilityDate',
          label: 'Compatibility date',
          initial: runtime.compatibilityDate,
          placeholder: '2026-01-31',
          mono: true,
          hint: 'YYYY-MM-DD. Leave as is unless you need a newer runtime.',
          check: (v) =>
            v || !runtime.compatibilityDate
              ? compatibilityDateProblem(v)
              : 'Enter a date; Cloudflare cannot clear it.',
        },
        {
          name: 'compatibilityFlags',
          label: 'Compatibility flags',
          initial: runtime.compatibilityFlags.join(', '),
          placeholder: 'nodejs_compat',
          mono: true,
          hint: 'Separated by commas or spaces. Replaces the whole list.',
          check: compatibilityFlagsProblem,
        },
      ]}
      toggles={[
        {
          name: 'failOpen',
          label: 'Fail open',
          hint: 'Requests pass through to the static assets when Functions error out.',
          initial: currentFailOpen,
        },
        {
          name: 'alwaysLatest',
          label: 'Always use the latest compatibility date',
          hint: 'New deployments use the newest date Cloudflare supports instead of the one above.',
          initial: runtime.alwaysUseLatestCompatibilityDate ?? false,
        },
        {
          name: 'smartPlacement',
          label: 'Smart Placement',
          hint: 'Runs Functions near the back end they call instead of near the visitor. Can lower latency for back-end-heavy requests.',
          initial: runtime.placementMode === 'smart',
        },
      ]}
      run={async ({ text, on }) => {
        const patch: RuntimePatch = {}
        if (text.compatibilityDate !== runtime.compatibilityDate)
          patch.compatibilityDate = text.compatibilityDate
        const flags = parseFlags(text.compatibilityFlags)
        if (!sameFlags(flags, runtime.compatibilityFlags))
          patch.compatibilityFlags = flags
        if (on.failOpen !== currentFailOpen) patch.failOpen = on.failOpen
        Object.assign(
          patch,
          runtimeSwitchPatch(runtime, {
            alwaysLatest: on.alwaysLatest,
            smartPlacement: on.smartPlacement,
          })
        )
        if (Object.keys(patch).length === 0) {
          toast.info('Already as requested; nothing changed')
          return
        }
        await run(patch)
      }}
      onClose={onClose}
    />
  )
}
