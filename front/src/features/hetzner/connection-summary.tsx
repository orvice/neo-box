import type { Connection } from '@/api/connections'

/** One line on the connection card for Hetzner Cloud. */
export function HetznerConnectionSummary({
  connection,
}: {
  connection: Connection
}) {
  void connection
  return (
    <p className='text-sm text-muted-foreground'>
      One Hetzner Cloud project · read-only live resources
    </p>
  )
}