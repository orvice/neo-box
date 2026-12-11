import { useEffect, useState, type ReactNode } from 'react'
import {
  CircleAlert,
  KeyRound,
  RefreshCw,
  Search,
  ShieldAlert,
} from 'lucide-react'
import { useHetznerFetching, useRefreshHetzner } from '@/api/hetzner'
import { cn } from '@/lib/utils'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { API_TOKEN_DOCS, hetznerProblem } from './format'

export const UNATTACHED_BILLED_HINT =
  'Still billed while unattached — detach or delete in Hetzner Cloud Console if unused.'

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

export function LabelBadges({ labels }: { labels: Record<string, string> }) {
  const entries = Object.entries(labels).sort(([a], [b]) => a.localeCompare(b))
  if (entries.length === 0) {
    return <span className='text-muted-foreground'>—</span>
  }
  return (
    <div className='flex max-w-md flex-wrap gap-1'>
      {entries.map(([key, val]) => (
        <Badge key={key} variant='outline' className='font-normal'>
          {val ? `${key}=${val}` : key}
        </Badge>
      ))}
    </div>
  )
}

export function UnattachedHint() {
  return (
    <span className='mt-0.5 block text-xs text-amber-700 dark:text-amber-400'>
      {UNATTACHED_BILLED_HINT}
    </span>
  )
}

export function ResourceSection({
  title,
  description,
  action,
  children,
}: {
  title: string
  description?: string
  action?: ReactNode
  children: ReactNode
}) {
  return (
    <section
      className='space-y-3'
      aria-labelledby={`hetzner-${title.replace(/\s+/g, '-')}`}
    >
      <div className='flex flex-wrap items-center justify-between gap-2'>
        <div>
          <h2
            id={`hetzner-${title.replace(/\s+/g, '-')}`}
            className='text-lg font-medium'
          >
            {title}
          </h2>
          {description && (
            <p className='text-sm text-muted-foreground'>{description}</p>
          )}
        </div>
        {action}
      </div>
      {children}
    </section>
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
