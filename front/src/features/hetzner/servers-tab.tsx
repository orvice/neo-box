import { useMemo, useState } from 'react'
import { Link } from '@tanstack/react-router'
import {
  useHetznerServers,
  type HetznerServerSummary,
  type ServerListQuery,
} from '@/api/hetzner'
import { formatBytes } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { DataTable, type Column } from '@/components/data-table'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { trafficQuotaLabel } from './format'
import { serverDetailLink } from './links'
import { ListFrame, ProblemAlert, SearchBox } from './list-parts'
import { ServerStatusBadge } from './server-detail-parts'
import {
  emptyServersMessage,
  filterServers,
  formatServerSpecs,
  parseLabelFilter,
  uniqueServerLocations,
  uniqueServerStatuses,
  type ServerFilters,
} from './servers'

const FETCH_ALL: ServerListQuery = {
  query: '',
  status: '',
  location: '',
  labelKey: '',
  labelValue: '',
}

const EMPTY_FILTERS: ServerFilters = {
  query: '',
  status: '',
  location: '',
  labelKey: '',
  labelValue: '',
}

export function HetznerServersTab({
  connectionId,
}: {
  connectionId: string
}) {
  const [filters, setFilters] = useState<ServerFilters>(EMPTY_FILTERS)
  const [labelInput, setLabelInput] = useState('')
  const servers = useHetznerServers(connectionId, FETCH_ALL)

  const all = useMemo(
    () => servers.data?.servers ?? [],
    [servers.data?.servers]
  )
  const visible = useMemo(() => filterServers(all, filters), [all, filters])
  const statuses = useMemo(() => uniqueServerStatuses(all), [all])
  const locations = useMemo(() => uniqueServerLocations(all), [all])

  const columns: Column<HetznerServerSummary>[] = [
    {
      header: 'Name',
      cell: (s) => (
        <Link
          {...serverDetailLink(connectionId, s.id)}
          className='font-medium hover:underline'
        >
          {s.name}
        </Link>
      ),
    },
    {
      header: 'Status',
      cell: (s) => <ServerStatusBadge status={s.status} />,
    },
    {
      header: 'Type',
      cell: (s) => (
        <div className='text-xs'>
          <div>{s.serverType?.name || '—'}</div>
          <div className='text-muted-foreground'>
            {formatServerSpecs(s.serverType)}
          </div>
        </div>
      ),
    },
    {
      header: 'Location',
      cell: (s) => (
        <span className='text-xs'>
          {s.location || '—'}
          {s.datacenter && s.datacenter !== s.location ? (
            <span className='text-muted-foreground'> · {s.datacenter}</span>
          ) : null}
        </span>
      ),
    },
    {
      header: 'IPs',
      cell: (s) => (
        <ul className='max-w-[14rem] space-y-0.5 font-mono text-xs'>
          {s.ipv4 && <li>{s.ipv4}</li>}
          {s.ipv6 && <li className='truncate text-muted-foreground'>{s.ipv6}</li>}
          {s.privateIps.map((ip) => (
            <li key={ip} className='text-muted-foreground'>
              {ip}
            </li>
          ))}
        </ul>
      ),
    },
    {
      header: 'Traffic',
      cell: (s) => (
        <div className='text-xs'>
          <div className='tabular-nums'>
            {formatBytes(s.traffic?.outgoingBytes ?? 0)}
          </div>
          <div className='text-muted-foreground'>
            {trafficQuotaLabel(
              s.traffic?.outgoingBytes ?? 0,
              s.traffic?.includedBytes ?? 0
            )}
          </div>
        </div>
      ),
    },
    {
      header: 'Backup',
      cell: (s) => (
        <Badge variant={s.backupEnabled ? 'secondary' : 'outline'}>
          {s.backupEnabled ? 'On' : 'Off'}
        </Badge>
      ),
    },
    {
      header: 'Labels',
      cell: (s) => {
        const entries = Object.entries(s.labels ?? {})
        if (!entries.length) return '—'
        return (
          <ul className='flex max-w-[12rem] flex-wrap gap-1'>
            {entries.slice(0, 3).map(([k, v]) => (
              <li key={k}>
                <Badge variant='outline' className='font-mono text-[10px]'>
                  {v ? `${k}=${v}` : k}
                </Badge>
              </li>
            ))}
            {entries.length > 3 && (
              <li className='text-xs text-muted-foreground'>
                +{entries.length - 3}
              </li>
            )}
          </ul>
        )
      },
    },
  ]

  if (servers.isError) {
    return <ProblemAlert error={servers.error} />
  }

  return (
    <ListFrame
      search={
        <SearchBox
          value={filters.query}
          onChange={(query) => setFilters((f) => ({ ...f, query }))}
          placeholder='Search servers'
        />
      }
      filters={
        <div className='flex flex-1 flex-wrap items-end gap-2'>
          <FilterSelect
            label='Status'
            value={filters.status || 'all'}
            onValueChange={(status) =>
              setFilters((f) => ({
                ...f,
                status: status === 'all' ? '' : status,
              }))
            }
            options={statuses}
          />
          <FilterSelect
            label='Location'
            value={filters.location || 'all'}
            onValueChange={(location) =>
              setFilters((f) => ({
                ...f,
                location: location === 'all' ? '' : location,
              }))
            }
            options={locations}
          />
          <div className='space-y-1'>
            <Label htmlFor='hetzner-label-filter' className='text-xs'>
              Label (key or key=value)
            </Label>
            <Input
              id='hetzner-label-filter'
              className='h-9 w-full sm:w-48'
              value={labelInput}
              onChange={(e) => {
                const v = e.target.value
                setLabelInput(v)
                const parsed = parseLabelFilter(v)
                setFilters((f) => ({
                  ...f,
                  labelKey: parsed.labelKey,
                  labelValue: parsed.labelValue,
                }))
              }}
              placeholder='env=prod'
            />
          </div>
        </div>
      }
    >
      <DataTable
        columns={columns}
        data={visible}
        isLoading={servers.isLoading}
        emptyMessage={emptyServersMessage(all.length, filters)}
      />
    </ListFrame>
  )
}

function FilterSelect({
  label,
  value,
  onValueChange,
  options,
}: {
  label: string
  value: string
  onValueChange: (value: string) => void
  options: string[]
}) {
  return (
    <div className='space-y-1'>
      <Label className='text-xs'>{label}</Label>
      <Select value={value} onValueChange={onValueChange}>
        <SelectTrigger className='h-9 w-[9rem]' aria-label={label}>
          <SelectValue placeholder='All' />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value='all'>All</SelectItem>
          {options.map((o) => (
            <SelectItem key={o} value={o}>
              {o}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  )
}