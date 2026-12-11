import { useState, type FormEvent } from 'react'
import { KeyRound } from 'lucide-react'
import { toast } from 'sonner'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Label } from '@/components/ui/label'
import { PasswordInput } from '@/components/password-input'
import { FormFooter, NameField } from '@/features/connections/form-parts'
import type { ProviderFormProps } from '@/features/connections/types'
import { API_TOKEN_DOCS } from './format'

export function HetznerConnectionForm({
  connection,
  pending,
  onSubmit,
  onCancel,
}: ProviderFormProps) {
  const [name, setName] = useState(connection?.name ?? '')
  const [apiToken, setApiToken] = useState('')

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
    onSubmit(name.trim(), {
      case: 'hetznerCloud',
      value: {
        apiToken: apiToken.trim(),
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

      <FormFooter pending={pending} onCancel={onCancel} />
    </form>
  )
}