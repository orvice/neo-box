import { useEffect, useState, type ReactNode } from 'react'
import {
  CircleAlert,
  KeyRound,
  RefreshCw,
  Search,
  ShieldAlert,
} from 'lucide-react'
import { Input } from '@/components/ui/input'
import {
  useHetznerFetching,
  useRefreshHetzner,
} from '@/api/hetzner'
import { cn } from '@/lib/utils'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { API_TOKEN_DOCS, hetznerProblem } from './format'

/** A search box that reports its value once typing pauses. */
export function SearchBox({
  value,
  onChange,
  placeholder,
}: {
  value: string
  onChange: (value: string) => void
  placeholder: string
}) {
  const [text, setText] = useState(value)
  useEffect(() => {
    if (text === value) return
    const t = setTimeout(() => onChange(text.trim()), 300)
    return () => clearTimeout(t)
  }, [text, value, onChange])
  return (
    <div className='relative w-full sm:w-72'>
      <Search className='absolute top-1/2 left-2.5 h-4 w-4 -translate-y-1/2 text-muted-foreground' />
      <Input
        value={text}
        onChange={(e) => setText(e.target.value)}
        placeholder={placeholder}
        className='ps-8'
        aria-label={placeholder}
      />
    </div>
  )
}

export function ListFrame({
  search,
  filters,
  children,
}: {
  search: ReactNode
  filters?: ReactNode
  children: ReactNode
}) {
  return (
    <div className='space-y-4'>
      <div className='flex flex-col gap-2 lg:flex-row lg:flex-wrap lg:items-center'>
        {search}
        {filters}
      </div>
      {children}
    </div>
  )
}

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