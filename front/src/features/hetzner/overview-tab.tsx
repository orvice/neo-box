import type { ReactNode } from 'react'
import {
  CircleAlert,
  Info,
  TriangleAlert,
} from 'lucide-react'
import {
  type HetznerFinding,
  type HetznerMonthlyCostEstimate,
  type HetznerReadIssue,
  type HetznerResourceCounts,
} from '@/api/hetzner'
import { cn } from '@/lib/utils'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Skeleton } from '@/components/ui/skeleton'
import {
  findingTone,
  formatEUR,
  formatReadIssueSource,
} from './format'
import { CostTrendCard } from './cost-trend-card'
import { budgetUsage, budgetUsageLabel } from './cost-trend'
import { ProblemAlert } from './list-parts'

/** Overview tab — rendered inside connection detail when data is fetched once. */
export function HetznerOverviewTab({
  connectionId,
  budgetEur,
  loading,
  error,
  counts,
  costEstimate,
  findings,
  issues,
}: {
  connectionId: string
  /** The connection's monthly budget in EUR net; 0 means none. */
  budgetEur: number
  loading: boolean
  error: unknown
  counts: HetznerResourceCounts | undefined
  costEstimate: HetznerMonthlyCostEstimate | undefined
  findings: HetznerFinding[]
  issues: HetznerReadIssue[]
}) {
  if (loading) {
    return (
      <div className='space-y-4'>
        <Skeleton className='h-32' />
        <Skeleton className='h-48' />
      </div>
    )
  }
  if (error) {
    return <ProblemAlert error={error} />
  }

  return (
    <div className='space-y-6'>
      {issues.length > 0 && <PartialReadAlert issues={issues} />}
      {counts && <ResourceCountsGrid counts={counts} />}
      {costEstimate && (
        <CostEstimateCard
          estimate={costEstimate}
          incomplete={!costEstimate.complete}
          budgetEur={budgetEur}
        />
      )}
      <CostTrendCard connectionId={connectionId} budgetEur={budgetEur} />
      <FindingsCard findings={findings} />
    </div>
  )
}

function PartialReadAlert({ issues }: { issues: HetznerReadIssue[] }) {
  return (
    <Alert>
      <TriangleAlert />
      <AlertTitle>Some data could not be loaded</AlertTitle>
      <AlertDescription>
        <p>
          The sections below show what succeeded. These categories failed:
        </p>
        <ul className='mt-2 list-disc space-y-1 ps-5 text-sm'>
          {issues.map((issue, i) => (
            <li key={`${issue.source}-${i}`}>
              <span className='font-medium'>
                {formatReadIssueSource(issue.source)}
              </span>
              {issue.message ? `: ${issue.message}` : null}
            </li>
          ))}
        </ul>
      </AlertDescription>
    </Alert>
  )
}

function Section({
  title,
  description,
  children,
}: {
  title: string
  description?: string
  children: ReactNode
}) {
  return (
    <section className='space-y-3'>
      <div>
        <h2 className='text-lg font-medium'>{title}</h2>
        {description && (
          <p className='text-sm text-muted-foreground'>{description}</p>
        )}
      </div>
      {children}
    </section>
  )
}

function ResourceCountsGrid({ counts }: { counts: HetznerResourceCounts }) {
  const items: { label: string; value: number }[] = [
    { label: 'Servers', value: counts.servers },
    { label: 'Volumes', value: counts.volumes },
    { label: 'Snapshots & backups', value: counts.images },
    { label: 'Firewalls', value: counts.firewalls },
    { label: 'Private networks', value: counts.networks },
    { label: 'Load balancers', value: counts.loadBalancers },
    { label: 'Primary IPs', value: counts.primaryIps },
    { label: 'Floating IPs', value: counts.floatingIps },
    { label: 'SSH keys', value: counts.sshKeys },
  ]

  return (
    <Section title='Resources' description='Live counts in this project.'>
      <div className='grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-5'>
        {items.map((item) => (
          <Card key={item.label}>
            <CardContent className='p-4'>
              <div className='text-xs text-muted-foreground'>{item.label}</div>
              <div className='mt-1 text-2xl font-semibold tabular-nums'>
                {item.value.toLocaleString()}
              </div>
            </CardContent>
          </Card>
        ))}
      </div>
    </Section>
  )
}

function CostEstimateCard({
  estimate,
  incomplete,
  budgetEur,
}: {
  estimate: HetznerMonthlyCostEstimate
  incomplete: boolean
  budgetEur: number
}) {
  const usage = budgetUsage(estimate.totalEurNet, budgetEur)
  const lines: { label: string; amount: number }[] = [
    { label: 'Servers', amount: estimate.serversEurNet },
    { label: 'Automatic backups', amount: estimate.backupsEurNet },
    { label: 'Primary IPv4', amount: estimate.primaryIpv4EurNet },
    { label: 'Volumes', amount: estimate.volumesEurNet },
    { label: 'Snapshots', amount: estimate.snapshotsEurNet },
    { label: 'Load balancers', amount: estimate.loadBalancersEurNet },
    { label: 'Floating IPs', amount: estimate.floatingIpsEurNet },
  ]

  return (
    <Card>
      <CardHeader>
        <div className='flex flex-wrap items-start justify-between gap-2'>
          <div>
            <CardTitle>Estimated monthly cost</CardTitle>
            <CardDescription>
              EUR net from live resources and Hetzner pricing — an estimate
              only. Excludes VAT and overage traffic; not an invoice.
            </CardDescription>
          </div>
          <div
            className='text-2xl font-semibold tabular-nums'
            title='Total estimated monthly charge'
          >
            {formatEUR(estimate.totalEurNet)}
          </div>
        </div>
        {usage && (
          <p
            className={cn(
              'text-sm',
              usage.over
                ? 'text-amber-600 dark:text-amber-400'
                : 'text-muted-foreground'
            )}
          >
            {budgetUsageLabel(usage)}
          </p>
        )}
      </CardHeader>
      <CardContent className='space-y-4'>
        {incomplete && (
          <Alert variant='default'>
            <Info />
            <AlertTitle>Cost estimate may be incomplete</AlertTitle>
            <AlertDescription>
              Pricing or one or more billable resource lists could not be read.
              Treat the total as a lower bound until all categories load.
            </AlertDescription>
          </Alert>
        )}
        <dl className='grid gap-2 sm:grid-cols-2'>
          {lines.map((line) => (
            <div
              key={line.label}
              className='flex items-center justify-between gap-4 text-sm'
            >
              <dt className='text-muted-foreground'>{line.label}</dt>
              <dd className='font-mono tabular-nums'>{formatEUR(line.amount)}</dd>
            </div>
          ))}
        </dl>
      </CardContent>
    </Card>
  )
}

function FindingsCard({ findings }: { findings: HetznerFinding[] }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>Findings</CardTitle>
        <CardDescription>
          Read-only hints from live resources (not alerts). Review in Hetzner
          Cloud Console before making changes.
        </CardDescription>
      </CardHeader>
      <CardContent>
        {findings.length === 0 ? (
          <p className='text-sm text-muted-foreground'>
            No findings for this project right now.
          </p>
        ) : (
          <ul className='space-y-3'>
            {findings.map((f, i) => (
              <FindingRow key={`${f.resourceId}-${f.kind}-${i}`} finding={f} />
            ))}
          </ul>
        )}
      </CardContent>
    </Card>
  )
}

function FindingRow({ finding: f }: { finding: HetznerFinding }) {
  const tone = findingTone(f.kind)
  return (
    <li
      className={cn(
        'flex gap-3 rounded-lg border p-3 text-sm',
        tone === 'warning' && 'border-amber-500/40 bg-amber-500/5',
        tone === 'info' && 'border-muted-foreground/20 bg-muted/30'
      )}
    >
      {tone === 'warning' ? (
        <TriangleAlert className='mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400' />
      ) : tone === 'info' ? (
        <Info className='mt-0.5 h-4 w-4 shrink-0 text-muted-foreground' />
      ) : (
        <CircleAlert className='mt-0.5 h-4 w-4 shrink-0 text-muted-foreground' />
      )}
      <div className='min-w-0 space-y-1'>
        <div className='flex flex-wrap items-center gap-2'>
          <span className='font-medium'>{f.title}</span>
          {f.resourceName && (
            <Badge variant='outline' className='font-normal'>
              {f.resourceName}
            </Badge>
          )}
        </div>
        {f.detail && (
          <p className='text-muted-foreground break-words'>{f.detail}</p>
        )}
      </div>
    </li>
  )
}