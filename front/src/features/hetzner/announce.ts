import { toast } from 'sonner'
import type { HetznerOperationResult } from '@/api/hetzner'
import { resultNotice } from './manage'

/** Tells the outcome of a finished write: done, already so, or not yet confirmed. */
export function announceResult(
  result: HetznerOperationResult | undefined,
  done: string
) {
  const n = resultNotice(result, done)
  if (n.tone === 'success') toast.success(n.message)
  else if (n.tone === 'warning') toast.warning(n.message, { duration: 10_000 })
  else toast.info(n.message)
}

/** The token hint shown next to write controls. */
export const READ_ONLY_TOKEN_HINT =
  'Changes need an API token with Read & Write permission. With a read-only token Hetzner refuses them and nothing is changed.'
