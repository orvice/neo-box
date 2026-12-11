import { HetznerImageType } from '@/gen/neobox/v1/hetzner_pb'
import { formatEUR } from './format'

export function formatSizeGb(gb: bigint | number) {
  return `${Number(gb).toLocaleString()} GB`
}

export function formatGiB(size: number) {
  return `${size.toLocaleString(undefined, { maximumFractionDigits: 2 })} GiB`
}

export type VolumeAttachment = {
  label: string
  unattached: boolean
}

export function volumeAttachmentSummary(
  serverId: string,
  serverName: string
): VolumeAttachment {
  if (!serverId) {
    return { label: 'Unattached', unattached: true }
  }
  return { label: serverName || serverId, unattached: false }
}

export function volumeDeviceSummary(linuxDevice: string, format: string) {
  const parts = [linuxDevice, format].filter(Boolean)
  return parts.length > 0 ? parts.join(' · ') : '—'
}

export function volumeMonthlyCostLabel(estimatedMonthlyEurNet: number) {
  if (!(estimatedMonthlyEurNet > 0)) return '—'
  return formatEUR(estimatedMonthlyEurNet)
}

export function imageTypeLabel(type: HetznerImageType) {
  switch (type) {
    case HetznerImageType.SNAPSHOT:
      return 'Snapshot'
    case HetznerImageType.BACKUP:
      return 'Backup'
    default:
      return '—'
  }
}

export function imageTitle(name: string, description: string) {
  if (name) return name
  if (description) return description
  return '—'
}

export function sourceServerSummary(sourceServerId: string, sourceServerName: string) {
  if (!sourceServerId) return '—'
  return sourceServerName || sourceServerId
}