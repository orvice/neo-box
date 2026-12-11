import {
  CircleAlert,
  KeyRound,
  RefreshCw,
  ShieldAlert,
} from 'lucide-react'
import {
  useHetznerFetching,
  useRefreshHetzner,
} from '@/api/hetzner'
import { cn } from '@/lib/utils'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { API_TOKEN_DOCS, hetznerProblem } from './format'

export function ProblemAlert({ error }: { error: unknown }) {
  const p = hetznerProblem(error)
  const Icon =
    p.kind === 'permission'
      ? ShieldAlert
      : p.kind === 'credentials'
        ? KeyRound
        : CircleAlert
  return (
    <Alert variant={p.kind === 'error' ? 'destructive' : 'default'}>
      <Icon />
      <AlertTitle>{p.title}</AlertTitle>
      <AlertDescription>
        <p className='break-words'>{p.message}</p>
        {p.kind === 'permission' && (
          <p>
            Use a read-only or read/write token with permission to list this
            resource in the Hetzner Cloud Console.{' '}
            <a
              href={API_TOKEN_DOCS}
              target='_blank'
              rel='noreferrer'
              className='underline underline-offset-2'
            >
              API tokens
            </a>
          </p>
        )}
        {p.kind === 'credentials' && (
          <p>Edit the connection and paste a valid project API token.</p>
        )}
      </AlertDescription>
    </Alert>
  )
}

/** Re-reads everything cached for this Hetzner connection. */
export function RefreshButton({ connectionId }: { connectionId: string }) {
  const refresh = useRefreshHetzner(connectionId)
  const fetching = useHetznerFetching(connectionId)
  return (
    <Button
      variant='outline'
      onClick={() => void refresh()}
      disabled={fetching > 0}
    >
      <RefreshCw className={cn('h-4 w-4', fetching > 0 && 'animate-spin')} />
      Refresh
    </Button>
  )
}