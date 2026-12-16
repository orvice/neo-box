import {
  HetznerOperationStatus,
  HetznerResourceKind,
  HetznerServerPowerAction,
  type HetznerOperationResult,
  type HetznerSnapshotPolicy,
} from '@/gen/neobox/v1/hetzner_pb'
import { timestampDate, type Timestamp } from '@bufbuild/protobuf/wkt'
import { formatRelativeTime } from './format'

// ---- Power -------------------------------------------------------------

export const powerActionLabel: Record<HetznerServerPowerAction, string> = {
  [HetznerServerPowerAction.UNSPECIFIED]: '—',
  [HetznerServerPowerAction.POWER_ON]: 'Power on',
  [HetznerServerPowerAction.SHUTDOWN]: 'Shut down',
  [HetznerServerPowerAction.REBOOT]: 'Reboot',
  [HetznerServerPowerAction.POWER_OFF]: 'Power off',
  [HetznerServerPowerAction.RESET]: 'Reset',
}

/** What each action does, shown in its confirm dialog. */
export const powerActionWarning: Partial<
  Record<HetznerServerPowerAction, string>
> = {
  [HetznerServerPowerAction.SHUTDOWN]:
    'Sends an ACPI shutdown. The server stops once the operating system has shut down; it is still billed while powered off.',
  [HetznerServerPowerAction.REBOOT]:
    'Sends an ACPI reboot request. Running processes are asked to stop first.',
  [HetznerServerPowerAction.POWER_OFF]:
    'Cuts the power immediately, like pulling the plug. Unsaved data and open files can be lost.',
  [HetznerServerPowerAction.RESET]:
    'Hard reset, like pressing the reset button. The operating system is not told, so unsaved data can be lost.',
}

/** The power actions that make sense for a server in this status. */
export function powerActionsFor(status: string): HetznerServerPowerAction[] {
  switch (status) {
    case 'running':
      return [
        HetznerServerPowerAction.SHUTDOWN,
        HetznerServerPowerAction.REBOOT,
        HetznerServerPowerAction.POWER_OFF,
        HetznerServerPowerAction.RESET,
      ]
    case 'off':
      return [HetznerServerPowerAction.POWER_ON]
    default:
      return []
  }
}

/** Every power action but "power on" interrupts a running server. */
export function powerActionNeedsConfirm(action: HetznerServerPowerAction) {
  return (
    action !== HetznerServerPowerAction.POWER_ON &&
    action !== HetznerServerPowerAction.UNSPECIFIED
  )
}

/** The forceful actions get a destructive-looking confirm button. */
export function powerActionIsForced(action: HetznerServerPowerAction) {
  return (
    action === HetznerServerPowerAction.POWER_OFF ||
    action === HetznerServerPowerAction.RESET
  )
}

// ---- Names, labels, keys -----------------------------------------------

const SERVER_NAME_RE = /^[a-zA-Z0-9]([a-zA-Z0-9\-.]{0,61}[a-zA-Z0-9])?$/
const LABEL_KEY_RE =
  /^([a-zA-Z0-9]([a-zA-Z0-9\-.]{0,251}[a-zA-Z0-9])?\/)?[a-zA-Z0-9]([a-zA-Z0-9\-_.]{0,61}[a-zA-Z0-9])?$/
const LABEL_VALUE_RE = /^([a-zA-Z0-9]([a-zA-Z0-9\-_.]{0,61}[a-zA-Z0-9])?)?$/
export const RESERVED_LABEL_PREFIX = 'neobox/'
export const MAX_LABELS = 50

/** The problem with a server name, or undefined when it is fine. */
export function checkServerName(name: string): string | undefined {
  const v = name.trim()
  if (!v) return 'Enter a name.'
  if (v.length > 63 || !SERVER_NAME_RE.test(v)) {
    return 'Use up to 63 letters, digits, "-" and "." (a hostname).'
  }
  return undefined
}

export type ParsedLabels =
  { ok: true; labels: Record<string, string> } | { ok: false; error: string }

/**
 * Parses labels typed one per line (or separated by commas) as `key=value`.
 * A bare `key` has an empty value.
 */
export function parseLabels(text: string): ParsedLabels {
  const labels: Record<string, string> = {}
  const entries = text
    .split(/[\n,]/)
    .map((s) => s.trim())
    .filter(Boolean)
  for (const entry of entries) {
    const eq = entry.indexOf('=')
    const key = (eq < 0 ? entry : entry.slice(0, eq)).trim()
    const value = eq < 0 ? '' : entry.slice(eq + 1).trim()
    if (!LABEL_KEY_RE.test(key)) {
      return { ok: false, error: `Invalid label key "${key}".` }
    }
    if (!LABEL_VALUE_RE.test(value)) {
      return {
        ok: false,
        error: `Invalid value for label "${key}": use up to 63 letters, digits, "-", "_" and ".".`,
      }
    }
    if (key.startsWith(RESERVED_LABEL_PREFIX)) {
      return {
        ok: false,
        error: `Label keys starting with "${RESERVED_LABEL_PREFIX}" are reserved for Neo Box.`,
      }
    }
    if (key in labels) {
      return { ok: false, error: `Label "${key}" is listed twice.` }
    }
    labels[key] = value
  }
  if (Object.keys(labels).length > MAX_LABELS) {
    return { ok: false, error: `At most ${MAX_LABELS} labels.` }
  }
  return { ok: true, labels }
}

/** Labels as the text `parseLabels` reads, one per line, sorted. */
export function formatLabels(labels: Record<string, string>): string {
  return Object.entries(labels)
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([k, v]) => (v ? `${k}=${v}` : k))
    .join('\n')
}

/** Check done in the form; the server validates again. */
export function checkLabelsText(text: string): string | undefined {
  const parsed = parseLabels(text)
  return parsed.ok ? undefined : parsed.error
}

const SSH_KEY_TYPES = [
  'ssh-ed25519',
  'ssh-rsa',
  'ecdsa-sha2-nistp256',
  'ecdsa-sha2-nistp384',
  'ecdsa-sha2-nistp521',
  'sk-ssh-ed25519@openssh.com',
  'sk-ecdsa-sha2-nistp256@openssh.com',
]

/** The problem with a pasted SSH public key, or undefined when it looks fine. */
export function checkSshPublicKey(raw: string): string | undefined {
  const v = raw.trim()
  if (!v) return 'Paste the public key.'
  if (v.includes('PRIVATE KEY')) {
    return 'This looks like a private key. Paste the public key (the .pub file) instead.'
  }
  if (/[\r\n]/.test(v)) return 'Paste a single key on one line.'
  const [type, blob] = v.split(/\s+/)
  if (!SSH_KEY_TYPES.includes(type)) {
    return 'Not an OpenSSH public key. It should start with "ssh-ed25519" or "ssh-rsa".'
  }
  if (!blob || !/^[A-Za-z0-9+/]+={0,3}$/.test(blob) || blob.length < 16) {
    return 'The key data after the type looks incomplete.'
  }
  return undefined
}

export function checkSshKeyName(name: string): string | undefined {
  const v = name.trim()
  if (!v) return 'Enter a name.'
  if (v.length > 255) return 'Use at most 255 characters.'
  return undefined
}

// ---- Volumes -----------------------------------------------------------

export const MAX_VOLUME_GB = 10240

/** The problem with a new volume size, or undefined when it can be used. */
export function checkVolumeResize(
  currentGb: number,
  raw: string
): string | undefined {
  const v = raw.trim()
  if (!v) return 'Enter the new size in GB.'
  if (!/^\d+$/.test(v)) return 'Enter a whole number of GB.'
  const next = Number(v)
  if (next <= currentGb) {
    return `A volume can only grow: enter more than ${currentGb} GB. Shrinking is not possible.`
  }
  if (next > MAX_VOLUME_GB) {
    return `The largest volume is ${MAX_VOLUME_GB.toLocaleString()} GB.`
  }
  return undefined
}

/**
 * What a resize adds to the bill, based on the volume's current estimate.
 * Empty when the price per GB is not known.
 */
export function volumeResizeCostHint(
  currentGb: number,
  currentMonthlyEur: number,
  nextGb: number
): string {
  if (!(currentGb > 0) || !(currentMonthlyEur > 0) || !(nextGb > currentGb)) {
    return ''
  }
  const perGb = currentMonthlyEur / currentGb
  const extra = (nextGb - currentGb) * perGb
  const total = nextGb * perGb
  const fmt = (n: number) => `€${n.toFixed(2)}`
  return `About ${fmt(extra)} more per month (${fmt(total)} in all, net). A resize cannot be undone.`
}

// ---- Snapshot policy ---------------------------------------------------

export const CRON_PRESETS: { label: string; expr: string }[] = [
  { label: 'Daily at 03:00', expr: '0 3 * * *' },
  { label: 'Weekly, Sunday 03:00', expr: '0 3 * * 0' },
  { label: 'Monthly, 1st at 03:00', expr: '0 3 1 * *' },
]

export const MAX_RETENTION = 50

const CRON_DESCRIPTORS = [
  '@hourly',
  '@daily',
  '@midnight',
  '@weekly',
  '@monthly',
  '@yearly',
  '@annually',
]

/**
 * A structural check of a cron schedule (five fields, or a descriptor such as
 * "@daily", optionally behind "CRON_TZ=Area/City "). The server validates the
 * values and that it runs at most once an hour.
 */
export function checkCronExpr(raw: string): string | undefined {
  let v = raw.trim()
  if (!v) return 'Enter a schedule.'
  v = v.replace(/^CRON_TZ=\S+\s+/, '')
  if (v.startsWith('@')) {
    return CRON_DESCRIPTORS.includes(v)
      ? undefined
      : 'Unknown schedule keyword.'
  }
  const fields = v.split(/\s+/)
  if (fields.length !== 5) {
    return 'Use five fields: minute hour day-of-month month day-of-week.'
  }
  if (fields.some((f) => !/^[\w*/,\-?]+$/.test(f))) {
    return 'A field has characters a cron schedule does not use.'
  }
  const [minute] = fields
  if (minute === '*' || /^\*\/([1-9]|[1-5]\d)$/.test(minute)) {
    // Every minute or every n minutes: runs more than once an hour unless
    // the hour field is a single value and n = 60 (not expressible).
    return 'Snapshots are billed storage: schedule at most one per hour.'
  }
  return undefined
}

export function checkRetention(raw: string): string | undefined {
  const v = raw.trim()
  if (!/^\d+$/.test(v)) return `Enter a number from 1 to ${MAX_RETENTION}.`
  const n = Number(v)
  if (n < 1 || n > MAX_RETENTION) {
    return `Keep between 1 and ${MAX_RETENTION} snapshots.`
  }
  return undefined
}

/** How a policy's last run reads in the UI. */
export function policyRunSummary(
  lastStatus: string,
  lastError: string
): { label: string; tone: 'success' | 'danger' | 'muted' } {
  switch (lastStatus) {
    case 'succeeded':
      return { label: 'Last run succeeded', tone: 'success' }
    case 'failed':
      return {
        label: lastError ? `Last run failed: ${lastError}` : 'Last run failed',
        tone: 'danger',
      }
    default:
      return { label: 'Not run yet', tone: 'muted' }
  }
}

// ---- Operation log -----------------------------------------------------

export const statusStyle: Record<
  HetznerOperationStatus,
  { label: string; className: string; hint?: string }
> = {
  [HetznerOperationStatus.UNSPECIFIED]: {
    label: '-',
    className: 'bg-muted text-muted-foreground',
  },
  [HetznerOperationStatus.PENDING]: {
    label: 'Pending',
    className: 'bg-warning-muted text-warning-foreground',
    hint: 'Recorded before it was sent, and no outcome was recorded since. Check the resource in Hetzner.',
  },
  [HetznerOperationStatus.SUCCEEDED]: {
    label: 'Succeeded',
    className: 'bg-success-muted text-success-foreground',
  },
  [HetznerOperationStatus.FAILED]: {
    label: 'Failed',
    className: 'bg-danger-muted text-danger-foreground',
  },
  [HetznerOperationStatus.UNKNOWN]: {
    label: 'Result unknown',
    className: 'bg-warning-muted text-warning-foreground',
    hint: 'Hetzner never confirmed it: the change may or may not have been made. It is not sent again.',
  },
}

export const resourceKindLabel: Record<HetznerResourceKind, string> = {
  [HetznerResourceKind.UNSPECIFIED]: '—',
  [HetznerResourceKind.SERVER]: 'Server',
  [HetznerResourceKind.FIREWALL]: 'Firewall',
  [HetznerResourceKind.SNAPSHOT]: 'Snapshot',
  [HetznerResourceKind.VOLUME]: 'Volume',
  [HetznerResourceKind.SSH_KEY]: 'SSH key',
}

const ACTION_LABELS: Record<string, string> = {
  power_on: 'Power on',
  shutdown: 'Shut down',
  reboot: 'Reboot',
  power_off: 'Power off',
  reset: 'Reset',
  enable_backups: 'Enable backups',
  disable_backups: 'Disable backups',
  set_protection: 'Change protection',
  update: 'Rename / labels',
  set_rules: 'Edit rules',
  apply_to_resources: 'Apply to targets',
  remove_from_resources: 'Remove from targets',
  create_snapshot: 'Create snapshot',
  scheduled_snapshot: 'Scheduled snapshot',
  prune_scheduled_snapshot: 'Prune old snapshot',
  delete: 'Delete',
  attach: 'Attach',
  detach: 'Detach',
  resize: 'Resize',
  create: 'Add',
}

/** The words for an action code; unknown codes are made readable. */
export function actionLabel(action: string): string {
  const known = ACTION_LABELS[action]
  if (known) return known
  const text = action.replace(/_/g, ' ').trim()
  return text ? text.charAt(0).toUpperCase() + text.slice(1) : '—'
}

/** `key: value` pairs of a before/after state, sorted, for the log. */
export function stateSummary(state: Record<string, string>): string {
  return Object.entries(state)
    .filter(([, v]) => v !== '')
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([k, v]) => `${k.replace(/_/g, ' ')}: ${v}`)
    .join('; ')
}

export type ResultNotice = {
  tone: 'success' | 'info' | 'warning'
  message: string
}

/**
 * What to tell the user after a write returned: the change was made, was
 * already in place, or Hetzner has not finished it yet.
 */
export function resultNotice(
  result: HetznerOperationResult | undefined,
  done: string
): ResultNotice {
  if (result?.noChange) {
    return { tone: 'info', message: 'Already in that state; nothing changed.' }
  }
  if (result && !result.completed) {
    return {
      tone: 'warning',
      message:
        'Hetzner has not confirmed it yet. It may still finish: refresh in a moment and check the Operations tab.',
    }
  }
  return { tone: 'success', message: done }
}

/** UTC, as the log is kept. */
export function formatUTC(ts: Timestamp | undefined) {
  if (!ts) return '-'
  return timestampDate(ts).toISOString().replace('T', ' ').slice(0, 19) + ' UTC'
}

/** The schedule line of a policy: cron, retention and the next run. */
export function policyScheduleSummary(p: HetznerSnapshotPolicy): string {
  const keep = `keep ${p.retentionCount}`
  if (!p.enabled) return `${p.cronExpr} · ${keep} · paused`
  const next = p.nextRunAt
    ? `next ${formatRelativeTime(p.nextRunAt)}`
    : 'not scheduled'
  return `${p.cronExpr} · ${keep} · ${next}`
}
