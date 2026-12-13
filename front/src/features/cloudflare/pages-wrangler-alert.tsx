import { Info } from 'lucide-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { WRANGLER_NOTICE } from './manage'

/**
 * Shown where a project is managed by a Wrangler config in its repository:
 * edits made here may be refused or overwritten by the next deployment.
 */
export function WranglerAlert({ show }: { show: boolean | undefined }) {
  if (!show) return null
  return (
    <Alert>
      <Info />
      <AlertTitle>Managed by Wrangler</AlertTitle>
      <AlertDescription>{WRANGLER_NOTICE}</AlertDescription>
    </Alert>
  )
}
