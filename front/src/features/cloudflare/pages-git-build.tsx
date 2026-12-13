import { useState, type FormEvent } from 'react'
import { Pause, Pencil, Play } from 'lucide-react'
import { toast } from 'sonner'
import type {
  CloudflarePagesGitBuildConfig,
  GitBuildPatch,
} from '@/api/cloudflare'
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
import { RadioGroup, RadioGroupItem } from '@/components/ui/radio-group'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import { changeError } from './access'
import {
  buildsPaused,
  parsePatterns,
  patternsProblem,
  previewSettingLabel,
  sameList,
  switchLabel,
} from './manage'
import { Field, FailureAlert, type Failure } from './manage-dialogs'
import { Section } from './section'

function PatternList({ patterns }: { patterns: string[] }) {
  if (patterns.length === 0)
    return <span className='text-xs text-muted-foreground'>None</span>
  return (
    <span className='flex flex-wrap gap-1'>
      {patterns.map((p) => (
        <Badge key={p} variant='secondary' className='font-mono'>
          {p}
        </Badge>
      ))}
    </span>
  )
}

/**
 * A Git project's auto-build policy: whether pushes build, which branches
 * get previews, and which paths trigger a build.
 */
export function GitBuildSection({
  config,
  loading,
  onEdit,
  onTogglePause,
}: {
  config: CloudflarePagesGitBuildConfig | undefined
  loading: boolean
  onEdit: () => void
  onTogglePause: () => void
}) {
  if (loading || !config)
    return (
      <Section title='Build triggers'>
        <Skeleton className='h-32 w-full' />
      </Section>
    )
  const paused = buildsPaused(config)
  const custom = config.previewDeploymentSetting === 'custom'
  return (
    <Section
      title='Build triggers'
      description='When a push to the connected repository starts a build.'
      action={
        <div className='flex gap-2'>
          <Button size='sm' variant='outline' onClick={onTogglePause}>
            {paused ? (
              <>
                <Play className='h-3.5 w-3.5' /> Resume builds
              </>
            ) : (
              <>
                <Pause className='h-3.5 w-3.5' /> Pause builds
              </>
            )}
          </Button>
          <Button size='sm' variant='outline' onClick={onEdit}>
            <Pencil className='h-3.5 w-3.5' /> Edit
          </Button>
        </div>
      }
    >
      <div className='rounded-md border p-4'>
        <dl className='grid grid-cols-[11rem_1fr] gap-x-3 gap-y-2 text-sm'>
          <dt className='text-muted-foreground'>Automatic builds</dt>
          <dd className='text-xs'>
            {paused ? (
              <Badge className='bg-warning-muted text-warning-foreground'>
                Paused
              </Badge>
            ) : (
              switchLabel(config.deploymentsEnabled)
            )}
          </dd>
          <dt className='text-muted-foreground'>Production deployments</dt>
          <dd className='text-xs'>
            {switchLabel(config.productionDeploymentsEnabled)}
          </dd>
          <dt className='text-muted-foreground'>Preview deployments</dt>
          <dd className='text-xs'>
            {previewSettingLabel(config.previewDeploymentSetting)}
          </dd>
          {custom && (
            <>
              <dt className='text-muted-foreground'>Preview branches</dt>
              <dd className='space-y-1'>
                <div className='flex items-center gap-2 text-xs'>
                  <span className='w-14 text-muted-foreground'>Include</span>
                  <PatternList patterns={config.previewBranchIncludes} />
                </div>
                <div className='flex items-center gap-2 text-xs'>
                  <span className='w-14 text-muted-foreground'>Exclude</span>
                  <PatternList patterns={config.previewBranchExcludes} />
                </div>
              </dd>
            </>
          )}
          <dt className='text-muted-foreground'>Pull request comments</dt>
          <dd className='text-xs'>{switchLabel(config.prCommentsEnabled)}</dd>
          <dt className='text-muted-foreground'>Build paths</dt>
          <dd className='space-y-1'>
            <div className='flex items-center gap-2 text-xs'>
              <span className='w-14 text-muted-foreground'>Include</span>
              <PatternList patterns={config.pathIncludes} />
            </div>
            <div className='flex items-center gap-2 text-xs'>
              <span className='w-14 text-muted-foreground'>Exclude</span>
              <PatternList patterns={config.pathExcludes} />
            </div>
          </dd>
        </dl>
      </div>
    </Section>
  )
}

/**
 * Edits the auto-build policy. Only what changed is sent; the repository and
 * its production branch are never touched.
 */
export function GitBuildDialog({
  config,
  run,
  onClose,
}: {
  config: CloudflarePagesGitBuildConfig
  run: (patch: GitBuildPatch) => Promise<void>
  onClose: () => void
}) {
  // An unset switch is on at Cloudflare.
  const current = {
    deploymentsEnabled: config.deploymentsEnabled ?? true,
    productionDeploymentsEnabled: config.productionDeploymentsEnabled ?? true,
    prCommentsEnabled: config.prCommentsEnabled ?? true,
    previewDeploymentSetting: config.previewDeploymentSetting || 'all',
  }
  const [on, setOn] = useState(current)
  const [text, setText] = useState({
    previewBranchIncludes: config.previewBranchIncludes.join('\n'),
    previewBranchExcludes: config.previewBranchExcludes.join('\n'),
    pathIncludes: config.pathIncludes.join('\n'),
    pathExcludes: config.pathExcludes.join('\n'),
  })
  const [errors, setErrors] = useState<Record<string, string>>({})
  const [failure, setFailure] = useState<Failure>()
  const [pending, setPending] = useState(false)

  const lists = [
    ['previewBranchIncludes', config.previewBranchIncludes],
    ['previewBranchExcludes', config.previewBranchExcludes],
    ['pathIncludes', config.pathIncludes],
    ['pathExcludes', config.pathExcludes],
  ] as const

  async function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (pending) return
    const found: Record<string, string> = {}
    for (const [k] of lists) {
      const problem = patternsProblem(text[k])
      if (problem) found[k] = problem
    }
    setErrors(found)
    if (Object.keys(found).length > 0) return

    const patch: GitBuildPatch = {}
    if (on.deploymentsEnabled !== current.deploymentsEnabled)
      patch.deploymentsEnabled = on.deploymentsEnabled
    if (
      on.productionDeploymentsEnabled !== current.productionDeploymentsEnabled
    )
      patch.productionDeploymentsEnabled = on.productionDeploymentsEnabled
    if (on.prCommentsEnabled !== current.prCommentsEnabled)
      patch.prCommentsEnabled = on.prCommentsEnabled
    if (on.previewDeploymentSetting !== current.previewDeploymentSetting)
      patch.previewDeploymentSetting = on.previewDeploymentSetting
    for (const [k, was] of lists) {
      const next = parsePatterns(text[k])
      if (!sameList(next, was)) patch[k] = next
    }
    if (Object.keys(patch).length === 0) {
      toast.info('Already as requested; nothing changed')
      onClose()
      return
    }
    setFailure(undefined)
    setPending(true)
    try {
      await run(patch)
      onClose()
    } catch (err) {
      setFailure(changeError(err, 'build triggers'))
      setPending(false)
    }
  }

  type SwitchName =
    'deploymentsEnabled' | 'productionDeploymentsEnabled' | 'prCommentsEnabled'
  const switches: [SwitchName, string, string][] = [
    [
      'deploymentsEnabled',
      'Automatic builds',
      'Turn off to pause every automatic build; manual deployments still work.',
    ],
    [
      'productionDeploymentsEnabled',
      'Production deployments',
      'Pushes to the production branch build and go live.',
    ],
    [
      'prCommentsEnabled',
      'Pull request comments',
      'Cloudflare comments the preview URL on pull requests.',
    ],
  ]

  return (
    <Dialog open onOpenChange={(open) => !open && !pending && onClose()}>
      <DialogContent className='max-h-[90vh] overflow-y-auto sm:max-w-xl'>
        <DialogHeader>
          <DialogTitle>Edit build triggers</DialogTitle>
          <DialogDescription>
            Applies to the next push. The repository and its production branch
            are not changed here.
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={handleSubmit} className='space-y-4'>
          {switches.map(([name, label, hint]) => (
            <div
              key={name}
              className='flex items-start gap-2 rounded-md border p-3'
            >
              <Checkbox
                id={`git-${name}`}
                checked={on[name]}
                onCheckedChange={(v) =>
                  setOn((o) => ({ ...o, [name]: v === true }))
                }
              />
              <div>
                <Label htmlFor={`git-${name}`}>{label}</Label>
                <p className='text-xs text-muted-foreground'>{hint}</p>
              </div>
            </div>
          ))}
          <Field label='Preview deployments' id='git-preview-setting'>
            <RadioGroup
              id='git-preview-setting'
              value={on.previewDeploymentSetting}
              onValueChange={(v) =>
                setOn((o) => ({ ...o, previewDeploymentSetting: v }))
              }
            >
              {(['all', 'custom', 'none'] as const).map((v) => (
                <div key={v} className='flex items-center gap-2'>
                  <RadioGroupItem value={v} id={`git-preview-${v}`} />
                  <Label htmlFor={`git-preview-${v}`}>
                    {previewSettingLabel(v)}
                  </Label>
                </div>
              ))}
            </RadioGroup>
          </Field>
          {on.previewDeploymentSetting === 'custom' && (
            <>
              <PatternField
                id='previewBranchIncludes'
                label='Preview branches to include'
                hint='One per line, wildcards allowed: feat/*'
                value={text.previewBranchIncludes}
                error={errors.previewBranchIncludes}
                onChange={(v) =>
                  setText((t) => ({ ...t, previewBranchIncludes: v }))
                }
              />
              <PatternField
                id='previewBranchExcludes'
                label='Preview branches to exclude'
                value={text.previewBranchExcludes}
                error={errors.previewBranchExcludes}
                onChange={(v) =>
                  setText((t) => ({ ...t, previewBranchExcludes: v }))
                }
              />
            </>
          )}
          <PatternField
            id='pathIncludes'
            label='Build only when these paths change'
            hint='One per line, wildcards allowed: src/*. Empty builds on every change.'
            value={text.pathIncludes}
            error={errors.pathIncludes}
            onChange={(v) => setText((t) => ({ ...t, pathIncludes: v }))}
          />
          <PatternField
            id='pathExcludes'
            label='Never build for changes only in these paths'
            hint='One per line: docs/*'
            value={text.pathExcludes}
            error={errors.pathExcludes}
            onChange={(v) => setText((t) => ({ ...t, pathExcludes: v }))}
          />
          {failure && <FailureAlert failure={failure} title='Not saved' />}
          <DialogFooter>
            <Button
              type='button'
              variant='outline'
              onClick={onClose}
              disabled={pending}
            >
              Cancel
            </Button>
            <Button type='submit' disabled={pending}>
              {pending ? 'Saving…' : 'Save build triggers'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function PatternField({
  id,
  label,
  hint,
  value,
  error,
  onChange,
}: {
  id: string
  label: string
  hint?: string
  value: string
  error?: string
  onChange: (v: string) => void
}) {
  return (
    <Field label={label} id={`git-${id}`} error={error} hint={hint}>
      <Textarea
        id={`git-${id}`}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        rows={3}
        className='font-mono text-xs'
        autoComplete='off'
        spellCheck={false}
      />
    </Field>
  )
}
