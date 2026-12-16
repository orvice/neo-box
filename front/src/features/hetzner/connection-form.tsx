import { useState, type FormEvent } from 'react'
import { KeyRound } from 'lucide-react'
import { toast } from 'sonner'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { PasswordInput } from '@/components/password-input'
import { FormFooter, NameField } from '@/features/connections/form-parts'
import type { ProviderFormProps } from '@/features/connections/types'
import { parseBudgetInput } from './cost-trend'
import { API_TOKEN_DOCS, hetznerConfig } from './format'

export function HetznerConnectionForm({
  connection,
  pending,
  onSubmit,
  onCancel,
}: ProviderFormProps) {
  const current = hetznerConfig(connection)
  const [name, setName] = useState(connection?.name ?? '')
  const [apiToken, setApiToken] = useState('')
  const [budget, setBudget] = useState(
    current?.monthlyBudgetEur ? String(current.monthlyBudgetEur) : ''
  )
  const [alerts, setAlerts] = useState(current?.alertsEnabled ?? true)

  function handleSubmit(e: FormEvent) {
    e.preventDefault()
    if (!name.trim()) {
      toast.error('Name is required')
      return
    }
    if (!connection && !apiToken.trim()) {
      toast.error('API token is required')
      return
    }
    const parsedBudget = parseBudgetInput(budget)
    if (!parsedBudget.ok) {
      toast.error(parsedBudget.error)
      return
    }
    onSubmit(name.trim(), {
      case: 'hetznerCloud',
      value: {
        apiToken: apiToken.trim(),
        monthlyBudgetEur: parsedBudget.value,
        alertsEnabled: alerts,
      },
    })
  }

  return (
    <form onSubmit={handleSubmit} className='space-y-4'>
      <Alert>
        <KeyRound />
        <AlertTitle>Read-only API token recommended</AlertTitle>
        <AlertDescription>
          <p>
            Neo Box only reads your Hetzner Cloud project live — it never
            modifies resources. Create a project token with{' '}
            <span className='font-medium'>Read-only</span> permissions in the{' '}
            <a
              href={API_TOKEN_DOCS}
              target='_blank'
              rel='noreferrer'
              className='underline underline-offset-2'
            >
              Hetzner Cloud API docs
            </a>
            . Read &amp; Write tokens also work for verification.
          </p>
        </AlertDescription>
      </Alert>

      <NameField
        value={name}
        onChange={setName}
        placeholder='Hetzner (production project)'
      />

      <div className='space-y-2'>
        <Label htmlFor='conn-hetzner-api-token'>Project API token</Label>
        <PasswordInput
          id='conn-hetzner-api-token'
          placeholder={
            connection
              ? 'Leave empty to keep the current token'
              : 'Paste your project API token'
          }
          value={apiToken}
          onChange={(e) => setApiToken(e.target.value)}
          autoComplete='off'
        />
      </div>

      <div className='flex items-center justify-between gap-4 rounded-md border p-3'>
        <div>
          <Label htmlFor='conn-hetzner-alerts'>Background alerts</Label>
          <p className='text-xs text-muted-foreground'>
            Checked hourly: traffic at 80% and 95% of the included amount,
            servers that go off, unhealthy load balancer targets, the budget,
            and paid resources left idle. Sent to your notification channels.
          </p>
        </div>
        <Switch
          id='conn-hetzner-alerts'
          checked={alerts}
          onCheckedChange={setAlerts}
        />
      </div>
      <div className='space-y-2'>
        <Label htmlFor='conn-hetzner-budget'>
          Monthly budget (EUR net, optional)
        </Label>
        <Input
          id='conn-hetzner-budget'
          type='number'
          min={0}
          step='1'
          placeholder='No budget'
          value={budget}
          onChange={(e) => setBudget(e.target.value)}
          disabled={!alerts}
        />
        <p className='text-xs text-muted-foreground'>
          An alert fires once a month when the estimated monthly cost goes over
          it. Needs background alerts on.
        </p>
      </div>

      <FormFooter pending={pending} onCancel={onCancel} />
    </form>
  )
}
