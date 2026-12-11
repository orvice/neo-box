import { toast } from 'sonner'

/** Copies text and reports success or failure. */
export async function copyToClipboard(text: string) {
  try {
    await navigator.clipboard.writeText(text)
    toast.success('Copied')
  } catch {
    toast.error('Could not copy')
  }
}