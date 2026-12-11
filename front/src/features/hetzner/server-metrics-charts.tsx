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
import { byteTicks, formatBytesTick } from '@/features/wasabi/format'
import { ProblemAlert } from './list-parts'
import {
  formatMetricsAxisTick,
  formatMetricsTimestamp,
  formatMetricValue,
  groupMetricsSeriesByUnit,
  mergeMetricsSeries,
  metricsChartConfig,
  METRICS_WINDOWS,
  metricsWindowLabel,
  type MetricUnitGroup,
  type MetricsChartRow,
} from './server-metrics'

const METRICS_CROSSHAIR = {
  stroke: 'hsl(var(--border))',
  strokeWidth: 1,
} as const

const UNIT_CHART: Record<
  MetricUnitGroup,
  { title: string; description: string }
> = {
  cpu: { title: 'CPU', description: 'CPU utilization from Hetzner (percent).' },
  iops: {
    title: 'Disk IOPS',
    description: 'Disk read and write operations per second.',
  },
  bandwidth: {
    title: 'Throughput',
    description: 'Bytes per second from Hetzner metrics.',
  },
  pps: {
    title: 'Packets per second',
    description: 'Network packet rates from Hetzner.',
  },
  other: {
    title: 'Metrics',
    description: 'Additional series from Hetzner.',
  },
}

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

  const diskCharts = useMemo(() => {
    const disk = metrics.data?.disk ?? []
    const groups = groupMetricsSeriesByUnit(disk)
    const order: MetricUnitGroup[] = ['iops', 'bandwidth', 'other']
    return order.flatMap((unit) => {
      const series = groups.get(unit)
      if (!series?.length) return []
      const meta = UNIT_CHART[unit]
      return [
        {
          key: `disk-${unit}`,
          title: `Disk · ${meta.title}`,
          description: meta.description,
          series,
          unit,
        },
      ]
    })
  }, [metrics.data?.disk])

  const networkCharts = useMemo(() => {
    const network = metrics.data?.network ?? []
    const groups = groupMetricsSeriesByUnit(network)
    const order: MetricUnitGroup[] = ['bandwidth', 'pps', 'other']
    return order.flatMap((unit) => {
      const series = groups.get(unit)
      if (!series?.length) return []
      const meta = UNIT_CHART[unit]
      return [
        {
          key: `network-${unit}`,
          title: `Network · ${meta.title}`,
          description: meta.description,
          series,
          unit,
        },
      ]
    })
  }, [metrics.data?.network])

  const hasSeries =
    cpu.length > 0 || diskCharts.length > 0 || networkCharts.length > 0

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
      ) : !hasSeries ? (
        <Card>
          <CardContent className='py-10 text-center text-sm text-muted-foreground'>
            No metrics returned for this window.
          </CardContent>
        </Card>
      ) : (
        <div
          className={cn('space-y-4 transition-opacity', stale && 'opacity-60')}
        >
          {cpu.length > 0 && (
            <SeriesMetricsCard
              title={UNIT_CHART.cpu.title}
              description={UNIT_CHART.cpu.description}
              series={cpu}
              window={window}
              unit='cpu'
            />
          )}
          {diskCharts.map((chart) => (
            <SeriesMetricsCard
              key={chart.key}
              title={chart.title}
              description={chart.description}
              series={chart.series}
              unit={chart.unit}
              window={window}
            />
          ))}
          {networkCharts.map((chart) => (
            <SeriesMetricsCard
              key={chart.key}
              title={chart.title}
              description={chart.description}
              series={chart.series}
              unit={chart.unit}
              window={window}
            />
          ))}
        </div>
      )}
    </section>
  )
}

function SeriesMetricsCard({
  title,
  description,
  series,
  window,
  unit,
}: {
  title: string
  description: string
  series: HetznerMetricsSeries[]
  window: HetznerMetricsWindow
  unit: MetricUnitGroup
}) {
  const { rows, keys } = useMemo(() => mergeMetricsSeries(series), [series])
  const config = useMemo(() => metricsChartConfig(series), [series])

  const maxY = Math.max(
    0,
    ...rows.flatMap((r) =>
      keys.map((k) => (typeof r[k] === 'number' ? (r[k] as number) : 0))
    )
  )
  const byteAxis = unit === 'bandwidth'
  const yTicks = byteAxis ? byteTicks(maxY) : undefined
  const yMax = byteAxis
    ? (yTicks?.[yTicks.length - 1] ?? maxY * 1.05)
    : maxY > 0
      ? maxY * 1.05
      : 1
  const axisSeries = keys[0] ?? series[0]?.name ?? 'cpu'

  return (
    <MetricsChartCard
      title={title}
      description={description}
      rows={rows}
      keys={keys}
      config={config}
      window={window}
      yDomain={[0, yMax]}
      yTicks={yTicks}
      axisSeries={axisSeries}
      byteAxis={byteAxis}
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
  yDomain,
  yTicks,
  axisSeries,
  byteAxis,
  children,
}: {
  title: string
  description: string
  rows: MetricsChartRow[]
  keys: string[]
  config: ChartConfig
  window: HetznerMetricsWindow
  yDomain: [number, number]
  yTicks?: number[]
  axisSeries: string
  byteAxis: boolean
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
                  domain={yDomain}
                  ticks={yTicks}
                  tickFormatter={(v) =>
                    byteAxis
                      ? formatBytesTick(Number(v))
                      : formatMetricValue(axisSeries, Number(v))
                  }
                />
                <ChartTooltip
                  cursor={METRICS_CROSSHAIR}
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