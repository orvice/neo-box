import type { Connection } from '@/api/connections'
import { alertsSummary } from './cost-trend'
import { hetznerConfig } from './format'

/** Two lines on the connection card for Hetzner Cloud. */
export function HetznerConnectionSummary({
  connection,
}: {
  connection: Connection
}) {
  return (
    <div className='space-y-1 text-sm text-muted-foreground'>
      <p>One Hetzner Cloud project · live resources</p>
      <p>{alertsSummary(hetznerConfig(connection))}</p>
    </div>
  )
}
