import { useState, type FormEvent } from 'react'
import { create } from '@bufbuild/protobuf'
import { Plus, Trash2 } from 'lucide-react'
import {
  HetznerFirewallTargetSchema,
  useHetznerChanges,
  useHetznerServers,
  type HetznerFirewall,
  type HetznerFirewallTarget,
} from '@/api/hetzner'
import { Button } from '@/components/ui/button'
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
import { Textarea } from '@/components/ui/textarea'
import { changeError } from '@/features/cloudflare/access'
import {
  FailureAlert,
  Field,
  type Failure,
} from '@/features/cloudflare/manage-dialogs'
import { announceResult } from './announce'
import { HetznerConfirmDialog } from './change-dialogs'
import {
  buildRuleChanges,
  checkRuleDraft,
  checkRuleList,
  checkTarget,
  draftFromRule,
  emptyDraft,
  MAX_FIREWALL_RULES,
  PROTOCOLS,
  protocolHasPort,
  type RuleDraft,
} from './firewall-rules'

/** Edits the rules of one firewall as a whole, sent as add/update/delete changes. */
export function FirewallRulesDialog({
  connectionId,
  firewall,
  onClose,
}: {
  connectionId: string
  firewall: HetznerFirewall
  onClose: () => void
}) {
  const changes = useHetznerChanges(connectionId)
  const [drafts, setDrafts] = useState<RuleDraft[]>(() =>
    firewall.rules.map((r, i) => draftFromRule(r, i))
  )
  const [showErrors, setShowErrors] = useState(false)
  const [problem, setProblem] = useState<string>()
  const [failure, setFailure] = useState<Failure>()
  const [pending, setPending] = useState(false)

  const update = (i: number, patch: Partial<RuleDraft>) =>
    setDrafts((ds) => ds.map((d, j) => (j === i ? { ...d, ...patch } : d)))

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (pending) return
    setShowErrors(true)
    const bad = checkRuleList(firewall.rules, drafts)
    setProblem(bad)
    if (bad) return
    setFailure(undefined)
    setPending(true)
    try {
      const result = await changes.editFirewallRules.mutateAsync({
        firewallId: firewall.id,
        changes: buildRuleChanges(firewall.rules, drafts),
      })
      announceResult(result, `Rules of ${firewall.name} saved.`)
      onClose()
    } catch (err) {
      setFailure(changeError(err, 'firewall rules', 'Hetzner'))
      setPending(false)
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && !pending && onClose()}>
      <DialogContent className='max-h-[90vh] overflow-y-auto sm:max-w-3xl'>
        <DialogHeader>
          <DialogTitle>Rules of {firewall.name}</DialogTitle>
          <DialogDescription>
            Rules you do not touch are kept exactly as they are. If someone
            changes this firewall while you edit, saving is refused so nothing
            is overwritten. A firewall allows only what its rules allow in each
            direction it has rules for.
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} className='space-y-4'>
          {drafts.length === 0 && (
            <p className='text-sm text-muted-foreground'>
              No rules. Saving an empty list removes every rule.
            </p>
          )}
          {drafts.map((d, i) => {
            const errs = showErrors ? checkRuleDraft(d) : {}
            const peerLabel =
              d.direction === 'inbound' ? 'Sources' : 'Destinations'
            return (
              <fieldset
                key={i}
                className='space-y-3 rounded-md border p-3'
                aria-label={`Rule ${i + 1}`}
              >
                <div className='flex items-center justify-between'>
                  <span className='text-sm font-medium'>Rule {i + 1}</span>
                  <Button
                    type='button'
                    size='sm'
                    variant='ghost'
                    onClick={() =>
                      setDrafts((ds) => ds.filter((_, j) => j !== i))
                    }
                    aria-label={`Remove rule ${i + 1}`}
                  >
                    <Trash2 className='h-4 w-4' />
                  </Button>
                </div>
                <div className='grid gap-3 sm:grid-cols-3'>
                  <Field label='Direction' id={`dir-${i}`}>
                    <Select
                      value={d.direction}
                      onValueChange={(v) =>
                        update(i, { direction: v as RuleDraft['direction'] })
                      }
                    >
                      <SelectTrigger id={`dir-${i}`}>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value='inbound'>Inbound</SelectItem>
                        <SelectItem value='outbound'>Outbound</SelectItem>
                      </SelectContent>
                    </Select>
                  </Field>
                  <Field
                    label='Protocol'
                    id={`proto-${i}`}
                    error={errs.protocol}
                  >
                    <Select
                      value={d.protocol}
                      onValueChange={(v) => update(i, { protocol: v })}
                    >
                      <SelectTrigger id={`proto-${i}`}>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {PROTOCOLS.map((p) => (
                          <SelectItem key={p} value={p}>
                            {p}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </Field>
                  <Field
                    label='Port'
                    id={`port-${i}`}
                    error={errs.port}
                    hint='80, 3000-4000 or any'
                  >
                    <Input
                      id={`port-${i}`}
                      value={protocolHasPort(d.protocol) ? d.port : ''}
                      disabled={!protocolHasPort(d.protocol)}
                      onChange={(e) => update(i, { port: e.target.value })}
                      className='font-mono'
                      autoComplete='off'
                    />
                  </Field>
                </div>
                <Field
                  label={`${peerLabel} (IP or CIDR, one per line)`}
                  id={`peers-${i}`}
                  error={errs.peers}
                >
                  <Textarea
                    id={`peers-${i}`}
                    value={d.peers}
                    onChange={(e) => update(i, { peers: e.target.value })}
                    placeholder={'0.0.0.0/0\n::/0'}
                    className='font-mono'
                    rows={2}
                  />
                </Field>
                <Field
                  label='Description'
                  id={`desc-${i}`}
                  error={errs.description}
                >
                  <Input
                    id={`desc-${i}`}
                    value={d.description}
                    onChange={(e) => update(i, { description: e.target.value })}
                    autoComplete='off'
                  />
                </Field>
              </fieldset>
            )
          })}
          <Button
            type='button'
            variant='outline'
            disabled={drafts.length >= MAX_FIREWALL_RULES}
            onClick={() => setDrafts((ds) => [...ds, emptyDraft()])}
          >
            <Plus className='h-4 w-4' /> Add rule
          </Button>
          {problem && showErrors && (
            <p className='text-sm text-danger-foreground' role='alert'>
              {problem}
            </p>
          )}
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
              {pending ? 'Saving…' : 'Save rules'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function targetLabel(
  t: HetznerFirewallTarget,
  serverNames: Record<string, string>
) {
  return t.serverId
    ? `Server ${serverNames[t.serverId] ?? t.serverId}`
    : `Label selector ${t.labelSelector}`
}

/** Where a firewall is applied: servers and label selectors, add and remove. */
export function FirewallTargetsDialog({
  connectionId,
  firewall,
  onClose,
}: {
  connectionId: string
  firewall: HetznerFirewall
  onClose: () => void
}) {
  const changes = useHetznerChanges(connectionId)
  const servers = useHetznerServers(connectionId, {
    query: '',
    status: '',
    location: '',
    labelKey: '',
    labelValue: '',
  })
  const serverNames = Object.fromEntries(
    (servers.data?.servers ?? []).map((s) => [s.id, s.name])
  )
  const [kind, setKind] = useState<'server' | 'selector'>('server')
  const [value, setValue] = useState('')
  const [problem, setProblem] = useState<string>()
  const [failure, setFailure] = useState<Failure>()
  const [pending, setPending] = useState(false)
  const [removing, setRemoving] = useState<HetznerFirewallTarget>()

  const applied: HetznerFirewallTarget[] = [
    ...(firewall.appliedTo?.serverIds ?? []).map((id) =>
      create(HetznerFirewallTargetSchema, { serverId: id })
    ),
    ...(firewall.appliedTo?.labelSelectors ?? []).map((s) =>
      create(HetznerFirewallTargetSchema, { labelSelector: s.selector })
    ),
  ]

  async function add(e: FormEvent) {
    e.preventDefault()
    if (pending) return
    const bad = checkTarget({ kind, value })
    setProblem(bad)
    if (bad) return
    setFailure(undefined)
    setPending(true)
    try {
      const target = create(HetznerFirewallTargetSchema, {
        serverId: kind === 'server' ? value.trim() : '',
        labelSelector: kind === 'selector' ? value.trim() : '',
      })
      const result = await changes.applyFirewall.mutateAsync({
        firewallId: firewall.id,
        targets: [target],
      })
      announceResult(result, `${firewall.name} applied.`)
      setValue('')
    } catch (err) {
      setFailure(changeError(err, 'firewall targets', 'Hetzner'))
    } finally {
      setPending(false)
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && !pending && onClose()}>
      <DialogContent className='sm:max-w-xl'>
        <DialogHeader>
          <DialogTitle>Where {firewall.name} applies</DialogTitle>
          <DialogDescription>
            Servers it is applied to directly, and label selectors: every server
            with matching labels, now or later, gets the firewall.
          </DialogDescription>
        </DialogHeader>
        <ul className='space-y-2 text-sm'>
          {applied.length === 0 && (
            <li className='text-muted-foreground'>Not applied to anything.</li>
          )}
          {applied.map((t) => (
            <li
              key={t.serverId || `sel:${t.labelSelector}`}
              className='flex items-center justify-between gap-2 rounded-md border p-2'
            >
              <span className='font-mono text-xs break-all'>
                {targetLabel(t, serverNames)}
              </span>
              <Button
                size='sm'
                variant='ghost'
                onClick={() => setRemoving(t)}
                aria-label={`Remove ${targetLabel(t, serverNames)}`}
              >
                <Trash2 className='h-4 w-4' />
              </Button>
            </li>
          ))}
        </ul>
        <form onSubmit={add} className='space-y-3 rounded-md border p-3'>
          <div className='grid gap-3 sm:grid-cols-[10rem_1fr]'>
            <Field label='Apply to' id='target-kind'>
              <Select
                value={kind}
                onValueChange={(v) => {
                  setKind(v as 'server' | 'selector')
                  setValue('')
                  setProblem(undefined)
                }}
              >
                <SelectTrigger id='target-kind'>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value='server'>A server</SelectItem>
                  <SelectItem value='selector'>A label selector</SelectItem>
                </SelectContent>
              </Select>
            </Field>
            {kind === 'server' ? (
              <Field label='Server' id='target-server' error={problem}>
                <Select value={value} onValueChange={setValue}>
                  <SelectTrigger id='target-server'>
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
              </Field>
            ) : (
              <Field
                label='Label selector'
                id='target-selector'
                error={problem}
                hint='For example env=prod or team in (core,infra)'
              >
                <Input
                  id='target-selector'
                  value={value}
                  onChange={(e) => setValue(e.target.value)}
                  className='font-mono'
                  autoComplete='off'
                />
              </Field>
            )}
          </div>
          {failure && <FailureAlert failure={failure} title='Not applied' />}
          <Button type='submit' disabled={pending}>
            {pending ? 'Applying…' : 'Apply'}
          </Button>
        </form>
        <DialogFooter>
          <Label className='sr-only'>Close</Label>
          <Button variant='outline' onClick={onClose} disabled={pending}>
            Close
          </Button>
        </DialogFooter>
        {removing && (
          <HetznerConfirmDialog
            title={`Remove ${firewall.name} from ${targetLabel(removing, serverNames)}?`}
            description='The firewall stops filtering traffic for it. The server may become reachable on ports the firewall blocked.'
            confirmLabel='Remove'
            what='firewall targets'
            run={async () => {
              const result = await changes.removeFirewall.mutateAsync({
                firewallId: firewall.id,
                targets: [removing],
              })
              announceResult(result, `${firewall.name} removed.`)
            }}
            onClose={() => setRemoving(undefined)}
          />
        )}
      </DialogContent>
    </Dialog>
  )
}
