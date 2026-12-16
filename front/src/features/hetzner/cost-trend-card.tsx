import { useMemo, useState } from 'react'
import { RefreshCw } from 'lucide-react'
import { Area, AreaChart, CartesianGrid, Line, XAxis, YAxis } from 'recharts'
import { toast } from 'sonner'
import {
  useHetznerDailySnapshots,
  useSyncHetznerDailySnapshot,
} from '@/api/hetzner'
import { formatBytes } from '@/lib/format'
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
import {
  formatDayLong,
  formatDayShort,
  todayUTC,
  addDays,
} from '@/features/wasabi/format'
import {
  COST_BREAKDOWN,
  COST_RANGES,
  budgetUsage,
  budgetUsageLabel,
  costAxisMax,
  costTicks,
  costTrend,
  formatCostDelta,
  formatEURTick,
  toCostRows,
} from './cost-trend'
import { formatEUR, hetznerProblem } from './format'
import { ProblemAlert } from './list-parts'
import { METRIC_PALETTE } from './palette'

const [BLUE, ORANGE] = METRIC_PALETTE

const chartConfig = {
  total: { label: 'Estimated monthly cost', theme: BLUE },
  budget: { label: 'Monthly budget', theme: ORANGE },
} satisfies ChartConfig

const CROSSHAIR = { stroke: 'var(--border)', strokeWidth: 1 } as const

/**
 * The estimated monthly cost (EUR net) over the last 30 or 90 days, from the
 * daily snapshots the background inspection stores, with the connection's
 * budget as a reference line and a table view of the breakdown.
 */
export function CostTrendCard({
  connectionId,
  budgetEur,
}: {
  connectionId: string
  budgetEur: number
}) {
  const [days, setDays] = useState<number>(30)
  const [view, setView] = useState<'chart' | 'table'>('chart')
  const snapshots = useHetznerDailySnapshots(connectionId, days)
  const sync = useSyncHetznerDailySnapshot(connectionId)
  const rows = useMemo(
    () => toCostRows(snapshots.data, budgetEur),
    [snapshots.data, budgetEur]
  )
  const trend = costTrend(rows)
  const latest = rows.at(-1)
  const ticks = costTicks(costAxisMax(rows))
  const to = todayUTC()
  const stale = snapshots.isPlaceholderData

  function syncNow() {
    sync.mutate(undefined, {
      onSuccess: () => toast.success("Today's snapshot is up to date"),
      onError: (e) => toast.error(hetznerProblem(e).message),
    })
  }

  return (
    <Card>
      <CardHeader className='flex flex-row flex-wrap items-start justify-between gap-4'>
        <div className='space-y-1.5'>
          <CardTitle>Monthly cost trend</CardTitle>
          <CardDescription>
            Estimated monthly cost in EUR net (excluding VAT and overage
            traffic), one point per UTC day. Neo Box records it once a day in
            the background.
          </CardDescription>
        </div>
        <div className='flex flex-wrap items-center gap-2'>
          {COST_RANGES.map((r) => (
            <Button
              key={r.days}
              size='sm'
              variant={days === r.days ? 'secondary' : 'ghost'}
              aria-pressed={days === r.days}
              onClick={() => setDays(r.days)}
            >
              {r.label}
            </Button>
          ))}
          <Button
            size='sm'
            variant='outline'
            onClick={syncNow}
            disabled={sync.isPending}
          >
            <RefreshCw
              className={cn('h-3.5 w-3.5', sync.isPending && 'animate-spin')}
            />
            Snapshot now
          </Button>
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
        </div>
      </CardHeader>
      <CardContent className='space-y-3'>
        {snapshots.isLoading ? (
          <Skeleton className='h-64' />
        ) : snapshots.error ? (
          <ProblemAlert error={snapshots.error} />
        ) : rows.length === 0 ? (
          <p className='py-10 text-center text-sm text-muted-foreground'>
            No snapshots in this range yet. The first one is taken within an
            hour of the server starting, or use “Snapshot now”.
          </p>
        ) : (
          <div
            className={cn(
              'space-y-3 transition-opacity',
              stale && 'opacity-60'
            )}
          >
            <p className='text-xs text-muted-foreground'>
              {formatDayLong(addDays(to, -(days - 1)))} – {formatDayLong(to)}{' '}
              (UTC)
              {trend && (
                <>
                  {' · '}
                  <span className='font-medium text-foreground'>
                    {formatCostDelta(trend)}
                  </span>{' '}
                  over {trend.days} recorded days
                </>
              )}
              {latest && latest.budget !== null && (
                <>
                  {' · '}
                  {budgetUsageLabel(budgetUsage(latest.total, latest.budget))}
                </>
              )}
            </p>
            {view === 'chart' ? (
              <ChartContainer config={chartConfig} className='h-64 w-full'>
                <AreaChart data={rows} margin={{ top: 8, right: 12, left: 4 }}>
                  <CartesianGrid vertical={false} />
                  <XAxis
                    dataKey='day'
                    tickLine={false}
                    axisLine={false}
                    tickMargin={8}
                    minTickGap={40}
                    tickFormatter={formatDayShort}
                  />
                  <YAxis
                    tickLine={false}
                    axisLine={false}
                    width={64}
                    className='tabular-nums'
                    ticks={ticks}
                    domain={[0, ticks[ticks.length - 1]]}
                    tickFormatter={formatEURTick}
                  />
                  <ChartTooltip cursor={CROSSHAIR} content={<CostTooltip />} />
                  <Area
                    dataKey='total'
                    type='linear'
                    stroke='var(--color-total)'
                    strokeWidth={2}
                    fill='var(--color-total)'
                    fillOpacity={0.1}
                    isAnimationActive={false}
                    activeDot={{ r: 4, strokeWidth: 2, stroke: 'var(--card)' }}
                  />
                  {rows[0].budget !== null && (
                    <Line
                      dataKey='budget'
                      type='linear'
                      stroke='var(--color-budget)'
                      strokeWidth={2}
                      strokeDasharray='6 4'
                      dot={false}
                      activeDot={false}
                      isAnimationActive={false}
                    />
                  )}
                </AreaChart>
              </ChartContainer>
            ) : (
              <div className='max-h-72 overflow-y-auto'>
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead>Day (UTC)</TableHead>
                      {COST_BREAKDOWN.map((c) => (
                        <TableHead key={c.key} className='text-right'>
                          {c.label}
                        </TableHead>
                      ))}
                      <TableHead className='text-right'>Traffic out</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {rows.toReversed().map((r) => (
                      <TableRow key={r.day}>
                        <TableCell>{formatDayLong(r.day)}</TableCell>
                        {COST_BREAKDOWN.map((c) => (
                          <TableCell
                            key={c.key}
                            className='text-right tabular-nums'
                          >
                            {formatEUR(r[c.key])}
                          </TableCell>
                        ))}
                        <TableCell className='text-right tabular-nums'>
                          {formatBytes(r.outgoingBytes)}
                        </TableCell>
                      </TableRow>
                    ))}
                  </TableBody>
                </Table>
              </div>
            )}
          </div>
        )}
      </CardContent>
    </Card>
  )
}

/** One row per series: a line key, the value (strong), then the label. */
function CostTooltip(props: React.ComponentProps<typeof ChartTooltipContent>) {
  return (
    <ChartTooltipContent
      {...props}
      labelFormatter={(value) => formatDayLong(String(value))}
      formatter={(value, name, item) => (
        <div className='flex items-center gap-2'>
          <span
            className='h-3 w-1 shrink-0 rounded-[2px]'
            style={{ background: item.color }}
          />
          <span className='font-medium text-foreground tabular-nums'>
            {formatEUR(Number(value))}
          </span>
          <span className='text-muted-foreground'>
            {chartConfig[String(name) as keyof typeof chartConfig]?.label ??
              name}
          </span>
        </div>
      )}
    />
  )
}
