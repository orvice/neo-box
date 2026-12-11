export function formatSshFingerprint(fingerprint: string) {
  return fingerprint || '—'
}

export function sshPublicKeyPreview(publicKey: string, max = 48) {
  if (!publicKey) return '—'
  if (publicKey.length <= max) return publicKey
  return `${publicKey.slice(0, max)}…`
}

export function sortedLabelEntries(labels: Record<string, string>) {
  return Object.entries(labels).sort(([a], [b]) => a.localeCompare(b))
}