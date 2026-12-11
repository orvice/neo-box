import { useMemo, useState, type ReactNode } from 'react'
import { Area, AreaChart, CartesianGrid, XAxis, YAxis } from 'recharts'
import {
  useHetznerServerMetrics,
  HetznerMetricsWindow,
  type HetznerMetricsSeries,
} from '@/api/hetzner'
import { cn } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  ChartContainer,
  ChartLegend,
  ChartLegendContent,
  ChartTooltip,
  ChartTooltipContent,
  type ChartConfig,
} from '@/components/ui/chart'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ProblemAlert } from './list-parts'
import {
  formatMetricsAxisTick,
  formatMetricsTimestamp,
  formatMetricValue,
  mergeMetricsSeries,
  metricsChartConfig,
  METRICS_WINDOWS,
  metricsWindowLabel,
  type MetricsChartRow,
} from './server-metrics'

export function ServerMetricsCharts({
  connectionId,
  serverId,
}: {
  connectionId: string
  serverId: string
}) {
  const [window, setWindow] = useState<HetznerMetricsWindow>(
    HetznerMetricsWindow.TWENTY_FOUR_HOURS
  )
  const metrics = useHetznerServerMetrics(connectionId, serverId, window)
  const stale = metrics.isPlaceholderData

  const cpu = metrics.data?.cpu ?? []
  const disk = metrics.data?.disk ?? []
  const network = metrics.data?.network ?? []

  return (
    <section className='space-y-4' aria-labelledby='server-metrics-heading'>
      <h2 id='server-metrics-heading' className='text-lg font-semibold'>
        Metrics
      </h2>
      <div className='flex flex-wrap items-center gap-2'>
        {METRICS_WINDOWS.map((w) => (
          <Button
            key={w}
            size='sm'
            variant={window === w ? 'secondary' : 'ghost'}
            aria-pressed={window === w}
            onClick={() => setWindow(w)}
          >
            {metricsWindowLabel(w)}
          </Button>
        ))}
      </div>

      {metrics.isLoading ? (
        <Skeleton className='h-72' />
      ) : metrics.error ? (
        <ProblemAlert error={metrics.error} />
      ) : !cpu.length && !disk.length && !network.length ? (
        <Card>
          <CardContent className='py-10 text-center text-sm text-muted-foreground'>
            No metrics returned for this window.
          </CardContent>
        </Card>
      ) : (
        <div
          className={cn('space-y-4 transition-opacity', stale && 'opacity-60')}
        >
          <MetricCategoryCard
            title='CPU'
            description='CPU utilization from Hetzner (percent).'
            series={cpu}
            window={window}
          />
          <MetricCategoryCard
            title='Disk'
            description='Disk IOPS and throughput from Hetzner.'
            series={disk}
            window={window}
          />
          <MetricCategoryCard
            title='Network'
            description='Inbound and outbound network throughput from Hetzner.'
            series={network}
            window={window}
          />
        </div>
      )}
    </section>
  )
}

function MetricCategoryCard({
  title,
  description,
  series,
  window,
}: {
  title: string
  description: string
  series: HetznerMetricsSeries[]
  window: HetznerMetricsWindow
}) {
  const { rows, keys } = useMemo(() => mergeMetricsSeries(series), [series])
  const config = useMemo(() => metricsChartConfig(series), [series])

  if (!series.length) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>{title}</CardTitle>
          <CardDescription>{description}</CardDescription>
        </CardHeader>
        <CardContent className='text-sm text-muted-foreground'>
          No {title.toLowerCase()} series in this window.
        </CardContent>
      </Card>
    )
  }

  const maxY = Math.max(
    0,
    ...rows.flatMap((r) =>
      keys.map((k) => (typeof r[k] === 'number' ? (r[k] as number) : 0))
    )
  )

  return (
    <MetricsChartCard
      title={title}
      description={description}
      rows={rows}
      keys={keys}
      config={config}
      window={window}
      maxY={maxY}
    />
  )
}

type ChartColumn = { key: string; label: string }

function MetricsChartCard({
  title,
  description,
  rows,
  keys,
  config,
  window,
  maxY,
  children,
}: {
  title: string
  description: string
  rows: MetricsChartRow[]
  keys: string[]
  config: ChartConfig
  window: HetznerMetricsWindow
  maxY: number
  children?: ReactNode
}) {
  const [view, setView] = useState<'chart' | 'table'>('chart')
  const columns: ChartColumn[] = keys.map((k) => ({
    key: k,
    label: config[k]?.label?.toString() ?? k,
  }))

  return (
    <Card>
      <CardHeader className='flex flex-row items-start justify-between gap-4'>
        <div className='space-y-1.5'>
          <CardTitle>{title}</CardTitle>
          <CardDescription>{description}</CardDescription>
        </div>
        <Tabs value={view} onValueChange={(v) => setView(v as typeof view)}>
          <TabsList className='h-8'>
            <TabsTrigger value='chart' className='text-xs'>
              Chart
            </TabsTrigger>
            <TabsTrigger value='table' className='text-xs'>
              Table
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </CardHeader>
      <CardContent>
        {view === 'chart' ? (
          children ?? (
            <ChartContainer config={config} className='h-64 w-full'>
              <AreaChart
                data={rows}
                margin={{ top: 8, right: 12, left: 4 }}
              >
                <CartesianGrid vertical={false} />
                <XAxis
                  dataKey='t'
                  type='number'
                  domain={['dataMin', 'dataMax']}
                  tickLine={false}
                  axisLine={false}
                  tickMargin={8}
                  minTickGap={40}
                  tickFormatter={(v) => formatMetricsAxisTick(Number(v), window)}
                />
                <YAxis
                  tickLine={false}
                  axisLine={false}
                  width={72}
                  className='tabular-nums'
                  domain={[0, maxY > 0 ? maxY * 1.05 : 1]}
                  tickFormatter={(v) =>
                    formatMetricValue(keys[0] ?? 'cpu', Number(v))
                  }
                />
                <ChartTooltip
                  content={
                    <MetricsTooltip config={config} seriesKeys={keys} window={window} />
                  }
                />
                {keys.map((k) => (
                  <Area
                    key={k}
                    dataKey={k}
                    type='linear'
                    stroke={`var(--color-${k})`}
                    strokeWidth={2}
                    fill={`var(--color-${k})`}
                    fillOpacity={0.1}
                    isAnimationActive={false}
                    connectNulls={false}
                    activeDot={{
                      r: 4,
                      strokeWidth: 2,
                      stroke: 'var(--card)',
                    }}
                  />
                ))}
                <ChartLegend content={<ChartLegendContent />} />
              </AreaChart>
            </ChartContainer>
          )
        ) : (
          <div className='max-h-64 overflow-y-auto'>
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>Time (UTC)</TableHead>
                  {columns.map((c) => (
                    <TableHead key={c.key} className='text-right'>
                      {c.label}
                    </TableHead>
                  ))}
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.toReversed().map((r) => (
                  <TableRow key={r.at}>
                    <TableCell>{formatMetricsTimestamp(String(r.at))}</TableCell>
                    {columns.map((c) => (
                      <TableCell
                        key={c.key}
                        className='text-right tabular-nums'
                      >
                        {typeof r[c.key] === 'number'
                          ? formatMetricValue(c.key, r[c.key] as number)
                          : '—'}
                      </TableCell>
                    ))}
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </div>
        )}
      </CardContent>
    </Card>
  )
}

function MetricsTooltip(
  props: React.ComponentProps<typeof ChartTooltipContent> & {
    config: ChartConfig
    seriesKeys: string[]
    window: HetznerMetricsWindow
  }
) {
  const { config, seriesKeys, window: _window, ...rest } = props
  return (
    <ChartTooltipContent
      {...rest}
      labelFormatter={(_, payload) => {
        const t = payload?.[0]?.payload?.t
        return typeof t === 'number'
          ? formatMetricsTimestamp(new Date(t).toISOString())
          : ''
      }}
      formatter={(value, name, item) => (
        <div className='flex items-center gap-2'>
          <span
            className='h-3 w-1 shrink-0 rounded-[2px]'
            style={{ background: item.color }}
          />
          <span className='font-medium text-foreground tabular-nums'>
            {formatMetricValue(String(name), Number(value))}
          </span>
          <span className='text-muted-foreground'>
            {config[String(name)]?.label ?? name}
          </span>
        </div>
      )}
    />
  )
}